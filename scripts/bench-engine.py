#!/usr/bin/env python3
"""Offline macOS MLX latency, throughput and memory probe. JSONL on stdout.

nice -n10 python3 scripts/bench-engine.py /path/to/audiosmith-engine \
    /path/to/models--mlx-community--Qwen3-TTS-12Hz-0.6B-CustomVoice-8bit/snapshots/049ef77fe8816b536193c0c25f9a214d17921282

One GPU worker per run. Cold = fresh process, not a purged disk/Metal cache.
Use the complete Apache-2.0 snapshot above (including tokenizer.json),
or --vad and the cached MIT mlx-community/silero-vad snapshot for a tiny run.
No microphones, playback, downloads, inherited credentials or user hub writes.
"""
import argparse
import base64
import ctypes
import hashlib
import json
from pathlib import Path
import signal
import subprocess
import tempfile
from time import monotonic
import wave

MODEL = "mlx-community/Qwen3-TTS-12Hz-0.6B-CustomVoice-8bit"


def memory(pid):
    # Darwin rusage_info_v0: UUID then 10 uint64_t fields (sys/resource.h).
    info = (ctypes.c_uint64 * 12)()
    if ctypes.CDLL(None).proc_pid_rusage(pid, 0, ctypes.byref(info)):
        raise RuntimeError("proc_pid_rusage failed")
    return dict(rss=info[8], footprint=info[9])


def call(worker, name, method, **params):
    pcm = bytearray()
    seq, final = 0, False
    metrics = {"phase": name}
    line = json.dumps(dict(id=name, method=method, params=params)) + "\n"
    start = monotonic()
    worker.stdin.write(line.encode())
    worker.stdin.flush()
    while True:
        raw = worker.stdout.readline()
        elapsed = (monotonic() - start) * 1000
        if not raw:
            raise RuntimeError(f"worker exited during {name}")
        msg = json.loads(raw)
        if msg.get("id") == name:
            if "error" in msg:
                raise RuntimeError(msg["error"])
            result = msg["result"]
            metrics["wallMs"] = elapsed
            break
        if msg.get("method") != "tts.chunk":
            continue
        p = msg["params"]
        if (final or p["job"] != name or p["seq"] != seq or p["channels"] != 1
                or p["sampleRate"] != 24000 or p["encoding"] != "pcm16le"):
            raise RuntimeError("unexpected chunk")
        data = base64.b64decode(p["data"], validate=True)
        final = p.get("final", False)
        if final != (not data) or len(data) % 2:
            raise RuntimeError("invalid chunk contents")
        if not final:
            if not seq:
                metrics.update(ttfaMs=elapsed, firstFrames=len(data) // 2)
            seq += 1
            pcm.extend(data)
    if method == "tts.synthesize":
        with wave.open(result["output"]) as wav:
            if (not final or not pcm or wav.getframerate() != 24000
                    or wav.getnchannels() != 1 or wav.getsampwidth() != 2
                    or wav.getnframes() != result["frames"]
                    or wav.readframes(wav.getnframes()) != pcm):
                raise RuntimeError("stream does not match WAV")
        metrics.update(audioSeconds=result["audioSeconds"], chunks=seq,
                       speed=result["audioSeconds"] * 1000 / elapsed,
                       pcmSHA256=hashlib.sha256(pcm).hexdigest())
    return metrics, result


def measure(worker, args, root, started):
    model = "mlx-community/silero-vad" if args.vad else MODEL
    hello, result = call(worker, "hello", "engine.hello", protocol=2, role="gpu",
                         app="bench", offline=True, cacheDir=str(root / "hub"))
    hello.update(startToHelloMs=(monotonic() - started) * 1000, device=result["device"])

    def record(row, loaded):
        _, stats = call(worker, "stats", "engine.stats")
        if stats["jobs"] or [m["model"] for m in stats["models"]] != ([model] if loaded else []):
            raise RuntimeError(f"unexpected worker state: {stats}")
        print(json.dumps(dict(row, mlx=stats["memory"], **memory(worker.pid))), flush=True)

    record(hello, False)
    for name in ("coldLoad", "residentLoad"):
        row, _ = call(worker, name, "models.load", model=model, path=args.snapshot, task="vad" if args.vad else "tts")
        record(row, True)
    if args.vad:
        audio = str(root / "silence.wav")
        with wave.open(audio, "wb") as wav:
            wav.setparams((1, 2, 16000, 0, "NONE", "not compressed"))
            wav.writeframes(bytes(16000 * 2 * 4))
    for i in range(args.warm + 1):
        if args.vad:
            row, result = call(worker, f"vad{i}", "vad.detect", model=model,
                               modelPath=args.snapshot, audio=audio)
            if result["audioSeconds"] != 4 or result["regions"]:
                raise RuntimeError("unexpected silence detection")
            row.update(audioSeconds=4, speed=4000 / row["wallMs"])
            record(row, True)
            continue
        row, _ = call(worker, f"take{i}", "tts.synthesize", model=model, modelPath=args.snapshot,
                      text="The sky is clear today. Let's walk down to the river.",
                      language="English", voice="Ryan", stream=True, seed=42, maxTokens=120,
                      output=dict(path=str(root / f"take{i}.wav"), bits=16))
        record(row, True)
    row, result = call(worker, "unload", "models.unload", model=model)
    if result["unloaded"] != [model]:
        raise RuntimeError("unload missed model")
    record(row, False)
    call(worker, "shutdown", "engine.shutdown")
    if worker.wait(timeout=5):
        raise RuntimeError("worker shutdown failed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine", type=Path)
    parser.add_argument("snapshot", type=Path)
    parser.add_argument("--warm", type=int, default=3)
    parser.add_argument("--vad", action="store_true")
    args = parser.parse_args()
    required = "model.safetensors" if args.vad else "tokenizer.json"
    if args.warm < 1 or not (args.snapshot / required).is_file():
        parser.error("need a complete snapshot and at least one warm run")
    args.snapshot = str(args.snapshot.resolve())
    profile = '(version 1)(allow default)(deny network*)(deny file-write* (subpath (param "MODEL")))'
    cmd = ["/usr/bin/sandbox-exec", "-D", "MODEL=" + args.snapshot, "-p", profile,
           str(args.engine.resolve()), "--role", "gpu"]
    with tempfile.TemporaryDirectory() as tmp:
        env = dict(HOME=tmp, CFFIXED_USER_HOME=tmp, TMPDIR=tmp, HF_HOME=tmp, PATH="/usr/bin:/bin")
        started = monotonic()
        worker = subprocess.Popen(cmd, cwd=tmp, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        try:
            signal.signal(signal.SIGALRM, timeout)
            signal.alarm(120 + args.warm * 60)
            measure(worker, args, Path(tmp), started)
        finally:
            signal.alarm(0)
            if worker.poll() is None:
                worker.kill()
                worker.wait()


def timeout(*_):
    raise TimeoutError("engine benchmark timed out")


if __name__ == "__main__":
    main()
