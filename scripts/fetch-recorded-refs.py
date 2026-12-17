#!/usr/bin/env python3
"""fetch-recorded-refs.py: stream, analyse and clean commercially-safe
open-source human speech references (Track B) for AudioSmith Discover voices.

Designed to be reused across es / fr / de / ko batches. Uses only the Python
standard library + curl + ffmpeg (no heavy datasets/torch install required).

Commands:
  scan   --source cml-tts --lang es --out DIR [--max-speakers 30] [--proxy URL]
  clean  --manifest MANIFEST.json --out CURATE_OUT [--denoise]

Supported compliant sources (commercial whitelist only):
  - cml-tts          (ylacombe/cml-tts, CC-BY-4.0, 24 kHz: es, fr, de)
  - thorsten-voice   (Thorsten-Voice/TV-44kHz-Full, CC0-1.0, 44.1 kHz: de)
  - zeroth-korean    (OpenSLR SLR40 / kresnik/zeroth_korean, CC-BY-4.0, 16 kHz: ko)
  - common-voice-17  (fsicoli/common_voice_17_0, CC0-1.0, 48 kHz: es, fr, de, ko)
"""
import argparse
import array
import json
import math
import os
import re
import statistics
import subprocess
import sys
import urllib.parse
import urllib.request
import wave

CML_CONFIG = {"es": "spanish", "fr": "french", "de": "german"}


def http_get_json(url, proxy=None, timeout=30):
    handlers = []
    if proxy:
        handlers.append(urllib.request.ProxyHandler({"http": proxy, "https": proxy}))
    opener = urllib.request.build_opener(*handlers)
    req = urllib.request.Request(url, headers={"User-Agent": "AudioSmith-Curate/1.0"})
    with opener.open(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def download_file(url, dst, proxy=None):
    cmd = ["curl", "-fsSL", "--retry", "3", "-o", dst]
    if proxy:
        cmd.extend(["-x", proxy])
    cmd.append(url)
    subprocess.run(cmd, check=True)


def analyze_wav(path):
    """Lightweight acoustic analysis (pure stdlib): duration, peak dBFS,
    RMS dBFS, estimated SNR dB, and median F0 Hz (for voice register triage)."""
    with wave.open(path, "rb") as wf:
        ch = wf.getnchannels()
        sw = wf.getsampwidth()
        sr = wf.getframerate()
        n = wf.getnframes()
        raw = wf.readframes(n)
    if sw != 2:
        raise ValueError(f"expected 16-bit PCM, got {sw*8}-bit")
    samples = array.array("h")
    samples.frombytes(raw)
    if ch > 1:
        samples = samples[::ch]
    dur = len(samples) / float(sr) if sr else 0.0
    if not samples:
        return {"duration": 0.0, "peak_db": -99.0, "rms_db": -99.0, "snr_db": 0.0, "f0_hz": 0.0}

    peak = max(abs(x) for x in samples) / 32768.0
    peak_db = 20.0 * math.log10(max(peak, 1e-9))
    rms = math.sqrt(sum((x / 32768.0) ** 2 for x in samples) / len(samples))
    rms_db = 20.0 * math.log10(max(rms, 1e-9))

    # Frame-level energy (20 ms) for SNR estimation (p90 speech vs p10 floor).
    win = max(1, int(sr * 0.02))
    frame_db = []
    for i in range(0, len(samples) - win, win):
        seg = samples[i : i + win]
        e = math.sqrt(sum((x / 32768.0) ** 2 for x in seg) / win)
        frame_db.append(20.0 * math.log10(max(e, 1e-9)))
    frame_db.sort()
    if len(frame_db) >= 10:
        noise_db = frame_db[max(0, int(len(frame_db) * 0.10))]
        speech_db = frame_db[min(len(frame_db) - 1, int(len(frame_db) * 0.90))]
        snr_db = speech_db - noise_db
    else:
        snr_db = 0.0

    # Rough median F0 via autocorrelation on voiced 40 ms frames (downsampled ~8 kHz).
    step = max(1, sr // 8000)
    ds = [samples[i] / 32768.0 for i in range(0, len(samples), step)]
    ds_sr = sr / step
    f_win = int(ds_sr * 0.04)
    min_lag = max(1, int(ds_sr / 340.0))
    max_lag = int(ds_sr / 65.0)
    f0s = []
    # Sample up to 60 frames evenly across the clip to keep runtime < 0.2s.
    stride = max(f_win, (len(ds) - f_win) // 60) if len(ds) > f_win else f_win
    for i in range(0, max(0, len(ds) - f_win), max(1, stride)):
        seg = ds[i : i + f_win]
        e = sum(x * x for x in seg)
        if e < 0.002 * f_win:
            continue
        mean = sum(seg) / f_win
        seg = [x - mean for x in seg]
        denom = sum(x * x for x in seg)
        if denom < 1e-9:
            continue
        best_lag, best_r = 0, 0.0
        for lag in range(min_lag, min(max_lag, f_win // 2)):
            num = sum(seg[j] * seg[j + lag] for j in range(f_win - lag))
            r = num / denom
            if r > best_r:
                best_r, best_lag = r, lag
        if best_r >= 0.45 and best_lag > 0:
            f0s.append(ds_sr / best_lag)

    f0_hz = statistics.median(f0s) if len(f0s) >= 3 else 0.0
    return {
        "duration": round(dur, 2),
        "peak_db": round(peak_db, 2),
        "rms_db": round(rms_db, 2),
        "snr_db": round(snr_db, 1),
        "f0_hz": round(f0_hz, 1),
    }


def clean_wav(src, dst, denoise=False):
    """Standard AudioSmith Track-B cleaning pipeline:
    80 Hz highpass -> trim outer silence keeping ~120 ms natural margins ->
    optional light denoise -> 24 kHz mono EBU R128 -18 LUFS (TP -1.5, LRA 7)."""
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    filters = [
        "highpass=f=80",
        "silenceremove=start_periods=1:start_duration=0.04:start_threshold=-45dB:detection=peak",
        "areverse",
        "silenceremove=start_periods=1:start_duration=0.04:start_threshold=-45dB:detection=peak",
        "areverse",
        "adelay=120|120",
        "apad=pad_dur=0.12",
    ]
    if denoise:
        filters.append("afftdn=nf=-25")
    filters.append("loudnorm=I=-18:TP=-1.5:LRA=7")
    cmd = [
        "ffmpeg", "-nostdin", "-loglevel", "error", "-y",
        "-i", src,
        "-af", ",".join(filters),
        "-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le",
        dst,
    ]
    subprocess.run(cmd, check=True)


def scan_cml_tts(lang, out_dir, max_speakers, proxy):
    cfg = CML_CONFIG.get(lang)
    if not cfg:
        sys.exit(f"cml-tts does not support lang={lang!r} (supported: {sorted(CML_CONFIG)})")
    raw_dir = os.path.join(out_dir, "raw")
    os.makedirs(raw_dir, exist_ok=True)

    # Probe spread offsets across train split to sample diverse speakers quickly.
    offsets = [0, 300, 700, 1200, 1800, 2500, 3400, 4500, 5800, 7200, 9000, 11000, 13500, 16000, 19000, 22000, 26000, 31000]
    by_spk = {}
    for off in offsets:
        if len(by_spk) >= max_speakers:
            break
        q = urllib.parse.urlencode({
            "dataset": "ylacombe/cml-tts", "config": cfg, "split": "train",
            "offset": off, "length": 100,
        })
        url = f"https://datasets-server.huggingface.co/rows?{q}"
        try:
            data = http_get_json(url, proxy=proxy)
        except Exception as e:
            print(f"warn: offset {off} failed: {e}", file=sys.stderr)
            continue
        for item in data.get("rows", []):
            row = item.get("row", {})
            spk = row.get("speaker_id")
            if spk is None or spk in by_spk:
                continue
            dur = float(row.get("duration") or 0)
            lev = float(row.get("levenshtein") if row.get("levenshtein") is not None else 99)
            text = (row.get("text") or "").strip()
            audio = row.get("audio") or []
            if not (8.5 <= dur <= 13.8):
                continue
            if lev > 2.0:
                continue
            if not text or not audio or not audio[0].get("src"):
                continue
            # Prefer clean prose without heavy archaic punctuation/numbers.
            if re.search(r"[0-9\[\]{}<>@#*_]", text):
                continue
            by_spk[spk] = {
                "source": "cml-tts",
                "sourceLicense": "CC-BY-4.0",
                "sourceRef": f"{cfg}/speaker_{spk}",
                "speaker_id": spk,
                "row_idx": item.get("row_idx"),
                "text": text,
                "transcript_wav2vec": (row.get("transcript_wav2vec") or "").strip(),
                "levenshtein": lev,
                "meta_duration": round(dur, 2),
                "num_words": row.get("num_words", len(text.split())),
                "audio_url": audio[0]["src"],
            }
            if len(by_spk) >= max_speakers:
                break

    results = []
    for spk, rec in sorted(by_spk.items()):
        wav_path = os.path.join(raw_dir, f"spk_{spk}.wav")
        try:
            download_file(rec["audio_url"], wav_path, proxy=proxy)
            stats = analyze_wav(wav_path)
        except Exception as e:
            print(f"warn: spk {spk} download/analyze failed: {e}", file=sys.stderr)
            continue
        rec.update(stats)
        rec["wav_path"] = wav_path
        rec["words_per_sec"] = round(rec["num_words"] / max(stats["duration"], 0.1), 2)
        rec.pop("audio_url", None)
        results.append(rec)
        print(
            f"spk={spk:5d} dur={stats['duration']:5.2f}s f0={stats['f0_hz']:5.1f}Hz "
            f"snr={stats['snr_db']:4.1f}dB peak={stats['peak_db']:5.1f}dB "
            f"wps={rec['words_per_sec']:4.2f} lev={rec['levenshtein']:.0f} | {rec['text'][:55]}",
            flush=True,
        )

    results.sort(key=lambda r: (r["f0_hz"], -r["snr_db"]))
    out_json = os.path.join(out_dir, "candidates.json")
    with open(out_json, "w", encoding="utf-8") as fp:
        json.dump(results, fp, ensure_ascii=False, indent=2)
    print(f"\nSaved {len(results)} speaker candidates to {out_json}")


def scan_zeroth_korean(out_dir, max_speakers, proxy):
    raw_dir = os.path.join(out_dir, "raw")
    os.makedirs(raw_dir, exist_ok=True)

    # Probe spread offsets across train (22k rows, 105 speakers) and test (457 rows, 10 speakers).
    probes = [("train", off) for off in (0, 500, 1200, 2000, 3000, 4200, 5500, 7000, 8600, 10200, 12000, 14000, 16000, 18000, 20000)]
    probes += [("test", 0), ("test", 200)]

    by_spk = {}
    for split, off in probes:
        if len(by_spk) >= max_speakers:
            break
        q = urllib.parse.urlencode({
            "dataset": "kresnik/zeroth_korean", "config": "default", "split": split,
            "offset": off, "length": 100,
        })
        url = f"https://datasets-server.huggingface.co/rows?{q}"
        try:
            data = http_get_json(url, proxy=proxy)
        except Exception as e:
            print(f"warn: {split} offset {off} failed: {e}", file=sys.stderr)
            continue
        for item in data.get("rows", []):
            row = item.get("row", {})
            spk = row.get("speaker_id")
            if spk is None or spk in by_spk:
                continue
            text = (row.get("text") or "").strip()
            audio = row.get("audio") or []
            # Korean reading speed ~5.5–7 chars/sec (incl. spaces): 55–95 chars ≈ 8.5–14 s.
            if not (55 <= len(text) <= 95):
                continue
            if not audio or not audio[0].get("src"):
                continue
            if re.search(r"[0-9A-Za-z\[\]{}<>@#*_]", text):
                continue
            by_spk[spk] = {
                "source": "zeroth-korean",
                "sourceLicense": "CC-BY-4.0",
                "sourceRef": f"{split}/speaker_{spk}",
                "speaker_id": spk,
                "utt_id": row.get("id", ""),
                "row_idx": item.get("row_idx"),
                "text": text,
                "audio_url": audio[0]["src"],
            }
            if len(by_spk) >= max_speakers:
                break

    results = []
    for spk, rec in sorted(by_spk.items()):
        flac_path = os.path.join(raw_dir, f"spk_{spk}.flac")
        wav_path = os.path.join(raw_dir, f"spk_{spk}.wav")
        try:
            download_file(rec["audio_url"], flac_path, proxy=proxy)
            subprocess.run(
                ["ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-i", flac_path, "-ac", "1", "-c:a", "pcm_s16le", wav_path],
                check=True,
            )
            os.remove(flac_path)
            stats = analyze_wav(wav_path)
        except Exception as e:
            print(f"warn: spk {spk} download/analyze failed: {e}", file=sys.stderr)
            continue
        if not (8.0 <= stats["duration"] <= 14.8):
            continue
        rec.update(stats)
        rec["wav_path"] = wav_path
        rec["chars_per_sec"] = round(len(rec["text"]) / max(stats["duration"], 0.1), 2)
        rec.pop("audio_url", None)
        results.append(rec)
        print(
            f"spk={spk:4d} dur={stats['duration']:5.2f}s f0={stats['f0_hz']:5.1f}Hz "
            f"snr={stats['snr_db']:4.1f}dB peak={stats['peak_db']:5.1f}dB "
            f"cps={rec['chars_per_sec']:4.2f} | {rec['text'][:42]}",
            flush=True,
        )

    results.sort(key=lambda r: (r["f0_hz"], -r["snr_db"]))
    out_json = os.path.join(out_dir, "candidates.json")
    with open(out_json, "w", encoding="utf-8") as fp:
        json.dump(results, fp, ensure_ascii=False, indent=2)
    print(f"\nSaved {len(results)} Zeroth-Korean speaker candidates to {out_json}")


def run_clean(manifest_path, curate_out, denoise):
    """Manifest format:
    {
      "cervantes-narrator": [
        {"wav_path": "...", "text": "...", "source": "cml-tts", "sourceLicense": "CC-BY-4.0", "sourceRef": "spanish/speaker_123"}
      ]
    }
    Writes cleaned WAV to CURATE_OUT/c-<id>/s<k>/cand0.wav and metadata to cand0.meta.json.
    """
    manifest = json.load(open(manifest_path, encoding="utf-8"))
    for vid, cands in manifest.items():
        for k, c in enumerate(cands):
            sdir = os.path.join(curate_out, f"c-{vid}", f"s{k}")
            os.makedirs(sdir, exist_ok=True)
            dst_wav = os.path.join(sdir, "cand0.wav")
            clean_wav(c["wav_path"], dst_wav, denoise=denoise)
            stats = analyze_wav(dst_wav)
            meta = {
                "text": c["text"],
                "source": c["source"],
                "sourceLicense": c["sourceLicense"],
                "sourceRef": c.get("sourceRef", ""),
                "stats": stats,
            }
            with open(os.path.join(sdir, "cand0.meta.json"), "w", encoding="utf-8") as fp:
                json.dump(meta, fp, ensure_ascii=False, indent=2)
            print(f"cleaned c-{vid}/s{k}: {stats['duration']}s peak={stats['peak_db']}dB snr={stats['snr_db']}dB f0={stats['f0_hz']}Hz")


def scan_thorsten_voice(out_dir, max_clips, proxy):
    raw_dir = os.path.join(out_dir, "raw")
    os.makedirs(raw_dir, exist_ok=True)

    # Probe spread offsets in TV-2021.02-Neutral (22,671 studio 44.1 kHz German sentences).
    offsets = [0, 400, 1000, 2000, 3500, 5000, 7000, 9000, 12000, 15000, 18000]
    picked = []
    seen_ids = set()
    for off in offsets:
        if len(picked) >= max_clips:
            break
        q = urllib.parse.urlencode({
            "dataset": "Thorsten-Voice/TV-44kHz-Full",
            "config": "TV-2021.02-Neutral",
            "split": "train",
            "offset": off,
            "length": 100,
        })
        url = f"https://datasets-server.huggingface.co/rows?{q}"
        try:
            data = http_get_json(url, proxy=proxy)
        except Exception as e:
            print(f"warn: thorsten offset {off} failed: {e}", file=sys.stderr)
            continue
        for item in data.get("rows", []):
            row = item.get("row", {})
            uid = str(row.get("id") or "")
            if not uid or uid in seen_ids:
                continue
            dur = float(row.get("durationSeconds") or 0)
            text = (row.get("text") or "").strip()
            audio = row.get("audio") or []
            if not (9.0 <= dur <= 13.5):
                continue
            if not text or not audio or not audio[0].get("src"):
                continue
            # Prefer clean neutral declarative prose without digits/symbols.
            if re.search(r"[0-9\[\]{}<>@#*_\"/]", text):
                continue
            if not text.endswith((".", "!", "?")):
                continue
            seen_ids.add(uid)
            short_id = uid.split("---")[-1][:12]
            picked.append({
                "source": "thorsten-voice",
                "sourceLicense": "CC0-1.0",
                "sourceRef": f"TV-2021.02-Neutral/{short_id}",
                "utt_id": uid,
                "row_idx": item.get("row_idx"),
                "text": text,
                "meta_duration": round(dur, 2),
                "audio_url": audio[0]["src"],
            })
            if len(picked) >= max_clips:
                break

    results = []
    for idx, rec in enumerate(picked):
        raw_path = os.path.join(raw_dir, f"tv_{idx:02d}_src.wav")
        wav_path = os.path.join(raw_dir, f"tv_{idx:02d}.wav")
        try:
            download_file(rec["audio_url"], raw_path, proxy=proxy)
            subprocess.run(
                ["ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-i", raw_path, "-ac", "1", "-c:a", "pcm_s16le", wav_path],
                check=True,
            )
            os.remove(raw_path)
            stats = analyze_wav(wav_path)
        except Exception as e:
            print(f"warn: thorsten {idx} download/analyze failed: {e}", file=sys.stderr)
            continue
        rec.update(stats)
        rec["wav_path"] = wav_path
        rec["words_per_sec"] = round(len(rec["text"].split()) / max(stats["duration"], 0.1), 2)
        rec.pop("audio_url", None)
        results.append(rec)
        print(
            f"tv={idx:02d} dur={stats['duration']:5.2f}s f0={stats['f0_hz']:5.1f}Hz "
            f"snr={stats['snr_db']:4.1f}dB peak={stats['peak_db']:5.1f}dB "
            f"wps={rec['words_per_sec']:4.2f} | {rec['text'][:55]}",
            flush=True,
        )

    results.sort(key=lambda r: (-r["snr_db"], abs(r["duration"] - 11.0)))
    out_json = os.path.join(out_dir, "candidates.json")
    with open(out_json, "w", encoding="utf-8") as fp:
        json.dump(results, fp, ensure_ascii=False, indent=2)
    print(f"\nSaved {len(results)} Thorsten-Voice candidates to {out_json}")


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)

    sc = sub.add_parser("scan")
    sc.add_argument("--source", default="cml-tts", choices=["cml-tts", "zeroth-korean", "thorsten-voice"])
    sc.add_argument("--lang", required=True)
    sc.add_argument("--out", required=True)
    sc.add_argument("--max-speakers", type=int, default=32)
    sc.add_argument("--proxy", default=os.environ.get("https_proxy", ""))

    cl = sub.add_parser("clean")
    cl.add_argument("--manifest", required=True)
    cl.add_argument("--out", required=True)
    cl.add_argument("--denoise", action="store_true")

    args = ap.parse_args()
    if args.cmd == "scan":
        if args.source == "cml-tts":
            scan_cml_tts(args.lang, args.out, args.max_speakers, args.proxy or None)
        elif args.source == "zeroth-korean":
            scan_zeroth_korean(args.out, args.max_speakers, args.proxy or None)
        elif args.source == "thorsten-voice":
            scan_thorsten_voice(args.out, args.max_speakers, args.proxy or None)
    elif args.cmd == "clean":
        run_clean(args.manifest, args.out, args.denoise)


if __name__ == "__main__":
    main()
