#!/usr/bin/env python3
"""Convert DeNA Irodori-TTS-v4.1-Small-PDD-4step + distilled DACVAE decoder
(w768-48k) into an offline MLX 8-bit model directory for AudioSmith.

Zero third-party dependencies beyond numpy (uses mlx.core if available,
otherwise a bit-exact pure-numpy MLX affine 8-bit quantizer).
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import struct
import subprocess
from pathlib import Path
from typing import Any

import numpy as np

PDD_REPO = "dena-ai/Irodori-TTS-v4.1-Small-PDD-4step"
DISTILLED_DEC_REPO = "dena-ai/Semantic-DACVAE-Japanese-32dim-Distilled-Decoder"
ENCODER_REF_REPO = "mlx-community/Irodori-TTS-v4.1-Small-MF-8bit"

DTYPE_FROM_ST = {
    "F32": np.float32,
    "F16": np.float16,
    "U32": np.uint32,
    "U8": np.uint8,
    "I32": np.int32,
    "I64": np.int64,
    "BF16": None,  # handled explicitly
}
ST_FROM_DTYPE = {
    np.dtype(np.float32): "F32",
    np.dtype(np.float16): "F16",
    np.dtype(np.uint32): "U32",
    np.dtype(np.uint8): "U8",
    np.dtype(np.int32): "I32",
    np.dtype(np.int64): "I64",
}

QUANT_PATTERNS = [
    re.compile(r"^blocks\.\d+\.attention\.(wq|wk|wv|wo|gate|wk_text|wv_text|wk_speaker|wv_speaker|wk_caption|wv_caption)\.weight$"),
    re.compile(r"^blocks\.\d+\.mlp\.(w1|w3)\.weight$"),
    re.compile(r"^pretrained_text_backbone\.backbone\.layers\.\d+\.(attn\.Wqkv|attn\.Wo|mlp\.Wi|mlp\.Wo)\.weight$"),
    re.compile(r"^speaker_encoder\.blocks\.\d+\.attention\.(wq|wk|wv|wo|gate)\.weight$"),
    re.compile(r"^speaker_encoder\.blocks\.\d+\.mlp\.(w1|w3)\.weight$"),
]


def load_safetensors(path: Path) -> tuple[dict[str, np.ndarray], dict[str, Any]]:
    with path.open("rb") as f:
        header_len = struct.unpack("<Q", f.read(8))[0]
        header = json.loads(f.read(header_len).decode("utf-8"))
        data_offset = 8 + header_len
        metadata = header.pop("__metadata__", {})
        tensors: dict[str, np.ndarray] = {}
        for name, info in header.items():
            dt_str = info["dtype"]
            shape = tuple(info["shape"])
            start, end = info["data_offsets"]
            f.seek(data_offset + start)
            raw = f.read(end - start)
            if dt_str == "BF16":
                u16 = np.frombuffer(raw, dtype=np.uint16).astype(np.uint32)
                arr = (u16 << 16).view(np.float32).reshape(shape)
            else:
                arr = np.frombuffer(raw, dtype=DTYPE_FROM_ST[dt_str]).reshape(shape).copy()
            tensors[name] = arr
    return tensors, metadata


def save_safetensors(path: Path, tensors: dict[str, np.ndarray], metadata: dict[str, str] | None = None) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    header: dict[str, Any] = {}
    if metadata:
        header["__metadata__"] = metadata
    chunks: list[bytes] = []
    offset = 0
    for name in sorted(tensors.keys()):
        arr = np.ascontiguousarray(tensors[name])
        raw = arr.tobytes()
        header[name] = {
            "dtype": ST_FROM_DTYPE[arr.dtype],
            "shape": list(arr.shape),
            "data_offsets": [offset, offset + len(raw)],
        }
        chunks.append(raw)
        offset += len(raw)
    header_bytes = json.dumps(header, separators=(",", ":")).encode("utf-8")
    pad = (8 - (len(header_bytes) % 8)) % 8
    header_bytes += b" " * pad
    with path.open("wb") as f:
        f.write(struct.pack("<Q", len(header_bytes)))
        f.write(header_bytes)
        for chunk in chunks:
            f.write(chunk)


def download_hf_file(repo: str, filename: str, dest: Path, revision: str = "main", retries: int = 5) -> Path:
    dest.parent.mkdir(parents=True, exist_ok=True)
    url = f"https://huggingface.co/{repo}/resolve/{revision}/{filename}"
    # Check remote Content-Length via HEAD so truncated cache files are resumed automatically.
    expected_size: int | None = None
    try:
        head = subprocess.run(
            ["curl", "-fsSIL", "--retry", "3", url],
            check=True,
            capture_output=True,
            text=True,
        )
        for line in head.stdout.splitlines():
            if line.lower().startswith("content-length:"):
                expected_size = int(line.split(":", 1)[1].strip())
    except Exception:
        expected_size = None

    if dest.exists() and dest.stat().st_size > 0:
        if expected_size is None or dest.stat().st_size == expected_size:
            return dest
        print(
            f"Resuming incomplete {dest} ({dest.stat().st_size} / {expected_size} bytes)",
            flush=True,
        )
        tmp = dest.with_suffix(dest.suffix + ".part")
        if not tmp.exists():
            dest.replace(tmp)
    else:
        tmp = dest.with_suffix(dest.suffix + ".part")

    print(f"Downloading {repo}/{filename} -> {dest}", flush=True)
    subprocess.run(
        [
            "curl", "-fL", "--retry", str(retries), "--retry-delay", "3",
            "-C", "-", "-o", str(tmp), url,
        ],
        check=True,
    )
    if expected_size is not None and tmp.stat().st_size != expected_size:
        raise RuntimeError(
            f"Download truncated for {url}: got {tmp.stat().st_size}, expected {expected_size}"
        )
    tmp.replace(dest)
    return dest


def quantize_affine_8bit(weight: np.ndarray, group_size: int = 64) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    """MLX-compatible affine 8-bit quantization (group_size=64, bits=8)."""
    try:
        import mlx.core as mx  # type: ignore

        w_mx = mx.array(weight.astype(np.float16))
        wq, scales, biases = mx.quantize(w_mx, group_size=group_size, bits=8, mode="affine")
        return np.array(wq), np.array(scales), np.array(biases)
    except ImportError:
        pass

    w_f32 = weight.astype(np.float16).astype(np.float32)
    out_dim, in_dim = w_f32.shape
    assert in_dim % group_size == 0
    grouped = w_f32.reshape(out_dim, in_dim // group_size, group_size)
    w_min = grouped.min(axis=-1, keepdims=True)
    w_max = grouped.max(axis=-1, keepdims=True)
    scale = (w_max - w_min) / 255.0
    safe_scale = np.where(scale == 0.0, 1.0, scale)
    q = np.clip(np.rint((grouped - w_min) / safe_scale), 0.0, 255.0).astype(np.uint8)
    q = np.where(scale == 0.0, np.uint8(0), q)

    q_u32 = q.reshape(out_dim, in_dim // 4, 4).astype(np.uint32)
    packed = q_u32[..., 0] | (q_u32[..., 1] << 8) | (q_u32[..., 2] << 16) | (q_u32[..., 3] << 24)
    scales = scale.squeeze(-1).astype(np.float16)
    biases = w_min.squeeze(-1).astype(np.float16)
    return packed, scales, biases


def should_quantize(bare_key: str, arr: np.ndarray, group_size: int) -> bool:
    if arr.ndim != 2 or arr.shape[1] % group_size != 0:
        return False
    return any(p.match(bare_key) for p in QUANT_PATTERNS)


def remap_pdd_key(raw_key: str) -> str:
    bare = raw_key[len("model."):] if raw_key.startswith("model.") else raw_key
    if bare.startswith("cond_module."):
        parts = bare.split(".")
        if len(parts) > 1 and parts[1].isdigit():
            parts.insert(1, "layers")
            bare = ".".join(parts)
    return f"model.{bare}"


def convert_dit(pdd_weights_path: Path, out_dir: Path, pdd_steps: int, group_size: int) -> None:
    print(f"Loading PDD checkpoint from {pdd_weights_path} ...")
    weights, metadata = load_safetensors(pdd_weights_path)
    dit_cfg = json.loads(metadata["config_json"])
    text_enc_cfg = json.loads(metadata["text_encoder_config_json"])

    dit_cfg["flow_parameterization"] = "pdd"
    dit_cfg["pdd_steps"] = pdd_steps
    dit_cfg["text_encoder_config"] = text_enc_cfg

    out_proj_w = weights["out_proj.weight"]
    expected_out = dit_cfg["latent_dim"] * dit_cfg.get("latent_patch_size", 1) * pdd_steps
    if out_proj_w.shape[0] != expected_out:
        raise ValueError(f"out_proj.weight rows {out_proj_w.shape[0]} != expected {expected_out}")

    out_tensors: dict[str, np.ndarray] = {}
    quant_count = 0
    for raw_key, arr in weights.items():
        bare = raw_key[len("model."):] if raw_key.startswith("model.") else raw_key
        mlx_key = remap_pdd_key(raw_key)
        if should_quantize(bare, arr, group_size):
            prefix = mlx_key[:-len(".weight")]
            wq, scales, biases = quantize_affine_8bit(arr, group_size=group_size)
            out_tensors[f"{prefix}.weight"] = wq
            out_tensors[f"{prefix}.scales"] = scales
            out_tensors[f"{prefix}.biases"] = biases
            quant_count += 1
        else:
            out_tensors[mlx_key] = arr.astype(np.float16) if arr.dtype == np.float32 else arr

    print(f"Converted DiT: {quant_count} layers quantized to 8-bit, {len(out_tensors)} output tensors.")
    save_safetensors(out_dir / "model.safetensors", out_tensors)

    quant_cfg = {"group_size": group_size, "bits": 8, "mode": "affine"}
    config = {
        "model_type": "irodori_tts",
        "sample_rate": 48000,
        "audio_downsample_factor": 1920,
        "max_text_length": dit_cfg.pop("max_text_len", 256),
        "max_caption_length": dit_cfg.pop("max_caption_len", 512),
        "max_speaker_latent_length": 6400,
        "ref_max_seconds": dit_cfg.pop("ref_max_seconds", 120.0),
        "dacvae_repo": "Aratako/Semantic-DACVAE-Japanese-32dim",
        "dit": dit_cfg,
        "sampler": {
            "num_steps": pdd_steps,
            "cfg_scale_text": 3.0,
            "cfg_scale_speaker": 5.0,
            "cfg_scale_caption": 3.0,
            "cfg_guidance_mode": "independent",
            "cfg_min_t": 0.5,
            "cfg_max_t": 1.0,
            "truncation_factor": None,
            "rescale_k": None,
            "rescale_sigma": None,
            "context_kv_cache": True,
            "speaker_kv_scale": None,
            "speaker_kv_min_t": 0.9,
            "speaker_kv_max_layers": None,
            "sequence_length": 750,
            "t_schedule_mode": "linear",
            "sway_coeff": -1.0,
            "duration_scale": 1.0,
            "min_seconds": 0.5,
            "max_seconds": 30.0,
        },
        "quantization": quant_cfg,
        "quantization_config": quant_cfg,
    }
    (out_dir / "config.json").write_text(json.dumps(config, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def convert_dacvae(
    orig_dacvae_weights: Path,
    distilled_dec_weights: Path,
    distilled_dec_config: Path,
    out_dacvae_dir: Path,
) -> None:
    print(f"Merging original DACVAE encoder + distilled decoder ({distilled_dec_weights}) ...")
    orig_tensors, _ = load_safetensors(orig_dacvae_weights)
    dec_tensors, _ = load_safetensors(distilled_dec_weights)
    dec_cfg = json.loads(distilled_dec_config.read_text(encoding="utf-8"))

    width = int(dec_cfg["width"])
    sample_rate = int(dec_cfg["sample_rate"])
    if sample_rate == 48000:
        decoder_rates = [12, 10, 8, 2]
    elif sample_rate == 24000:
        decoder_rates = [12, 10, 4, 2]
    else:
        raise ValueError(f"Unsupported distilled decoder sample_rate: {sample_rate}")

    merged: dict[str, np.ndarray] = {}
    for k, v in orig_tensors.items():
        if k.startswith("encoder.") or k.startswith("quantizer_in_proj."):
            merged[k] = v.astype(np.float32)

    consumed: set[str] = set()

    def take(name: str) -> np.ndarray:
        consumed.add(name)
        return dec_tensors[name].astype(np.float32)

    # projection & intro (PyTorch Conv1d: [O, I, K] -> MLX: [O, K, I])
    merged["distilled_decoder.projection.weight"] = np.transpose(take("projection.weight"), (0, 2, 1))
    merged["distilled_decoder.projection.bias"] = take("projection.bias")
    merged["distilled_decoder.intro.weight"] = np.transpose(take("intro.weight"), (0, 2, 1))
    merged["distilled_decoder.intro.bias"] = take("intro.bias")

    # blocks 0..3
    for i in range(len(decoder_rates)):
        p = f"blocks.{i}"
        dst = f"distilled_decoder.blocks.{i}"
        # Snake alpha: [1, C, 1] -> [1, 1, C]
        merged[f"{dst}.act.alpha"] = np.transpose(take(f"{p}.0.alpha"), (0, 2, 1))
        # ConvTranspose1d weight: PyTorch [I, O, K] -> MLX [O, K, I]
        merged[f"{dst}.upsample.weight"] = np.transpose(take(f"{p}.1.weight"), (1, 2, 0))
        merged[f"{dst}.upsample.bias"] = take(f"{p}.1.bias")
        for sub_idx, res_name in ((2, "res1"), (3, "res2"), (4, "res3")):
            sp = f"{p}.{sub_idx}.layers"
            rdst = f"{dst}.{res_name}"
            merged[f"{rdst}.act1.alpha"] = np.transpose(take(f"{sp}.0.alpha"), (0, 2, 1))
            merged[f"{rdst}.conv1.weight"] = np.transpose(take(f"{sp}.1.weight"), (0, 2, 1))
            merged[f"{rdst}.conv1.bias"] = take(f"{sp}.1.bias")
            merged[f"{rdst}.act2.alpha"] = np.transpose(take(f"{sp}.2.alpha"), (0, 2, 1))
            merged[f"{rdst}.conv2.weight"] = np.transpose(take(f"{sp}.3.weight"), (0, 2, 1))
            merged[f"{rdst}.conv2.bias"] = take(f"{sp}.3.bias")

    # post
    merged["distilled_decoder.snake_out.alpha"] = np.transpose(take("post.0.alpha"), (0, 2, 1))
    merged["distilled_decoder.conv_out.weight"] = np.transpose(take("post.1.weight"), (0, 2, 1))
    merged["distilled_decoder.conv_out.bias"] = take("post.1.bias")

    unused = set(dec_tensors.keys()) - consumed
    if unused:
        raise ValueError(f"Unmapped distilled decoder keys: {sorted(unused)}")

    out_dacvae_dir.mkdir(parents=True, exist_ok=True)
    save_safetensors(out_dacvae_dir / "model.safetensors", merged)

    dacvae_config = {
        "encoder_dim": 64,
        "encoder_rates": [2, 8, 10, 12],
        "latent_dim": 1024,
        "decoder_dim": width,
        "decoder_rates": decoder_rates,
        "n_codebooks": 16,
        "codebook_size": 1024,
        "quantizer_dropout": False,
        "sample_rate": sample_rate,
        "codebook_dim": 32,
        "distilled_decoder": True,
    }
    (out_dacvae_dir / "config.json").write_text(json.dumps(dacvae_config, indent=2) + "\n", encoding="utf-8")
    print(f"Merged DACVAE: {len(merged)} tensors (encoder + distilled {width}-{sample_rate // 1000}k).")


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        while True:
            b = f.read(1024 * 1024)
            if not b:
                break
            h.update(b)
    return h.hexdigest()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", required=True, type=Path)
    parser.add_argument("--cache-dir", default=Path("/tmp/irodori-pdd-convert-cache"), type=Path)
    parser.add_argument("--encoder-dacvae-dir", type=Path, default=None,
                        help="Local directory containing original MLX dacvae/model.safetensors (optional)")
    parser.add_argument("--decoder-variant", default="w768-48k", choices=["w768-48k", "w384-48k"])
    parser.add_argument("--pdd-steps", type=int, default=4)
    parser.add_argument("--group-size", type=int, default=64)
    args = parser.parse_args()

    out_dir: Path = args.output_dir
    cache: Path = args.cache_dir
    out_dir.mkdir(parents=True, exist_ok=True)

    pdd_weights = download_hf_file(PDD_REPO, "model.safetensors", cache / "pdd" / "model.safetensors")
    tok_json = download_hf_file(PDD_REPO, "tokenizer/tokenizer.json", cache / "pdd" / "tokenizer" / "tokenizer.json")
    tok_cfg = download_hf_file(PDD_REPO, "tokenizer/tokenizer_config.json", cache / "pdd" / "tokenizer" / "tokenizer_config.json")
    pdd_lic = download_hf_file(PDD_REPO, "LICENSE", cache / "pdd" / "LICENSE")

    dec_weights = download_hf_file(
        DISTILLED_DEC_REPO, f"{args.decoder_variant}/model.safetensors",
        cache / "distilled_dec" / args.decoder_variant / "model.safetensors",
    )
    dec_cfg = download_hf_file(
        DISTILLED_DEC_REPO, f"{args.decoder_variant}/config.json",
        cache / "distilled_dec" / args.decoder_variant / "config.json",
    )
    dec_lic = download_hf_file(DISTILLED_DEC_REPO, "LICENSE", cache / "distilled_dec" / "LICENSE")

    if args.encoder_dacvae_dir is not None:
        orig_dacvae_weights = args.encoder_dacvae_dir / "model.safetensors"
    else:
        orig_dacvae_weights = download_hf_file(
            ENCODER_REF_REPO, "dacvae/model.safetensors",
            cache / "orig_dacvae" / "model.safetensors",
        )

    convert_dit(pdd_weights, out_dir, pdd_steps=args.pdd_steps, group_size=args.group_size)
    convert_dacvae(orig_dacvae_weights, dec_weights, dec_cfg, out_dir / "dacvae")

    tok_out = out_dir / "tokenizer"
    tok_out.mkdir(parents=True, exist_ok=True)
    shutil.copy2(tok_json, tok_out / "tokenizer.json")
    shutil.copy2(tok_cfg, tok_out / "tokenizer_config.json")
    # Distilled decoder LICENSE includes both MIT and Apache-2.0 texts.
    shutil.copy2(dec_lic if dec_lic.stat().st_size >= pdd_lic.stat().st_size else pdd_lic, out_dir / "LICENSE")

    total = 0
    manifest = []
    print("\n=== Output Manifest ===")
    for p in sorted(out_dir.rglob("*")):
        if p.is_file():
            rel = p.relative_to(out_dir).as_posix()
            sz = p.stat().st_size
            digest = sha256_file(p)
            total += sz
            manifest.append({"path": rel, "size": sz, "sha256": digest})
            print(f"  {rel:36s} {sz:12d}  {digest}")
    print(f"Total size: {total} bytes ({total / (1024 ** 3):.3f} GiB)")


if __name__ == "__main__":
    main()
