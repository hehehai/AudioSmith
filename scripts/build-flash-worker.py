"""Single-stage ACE Music MLX worker. Started by internal/music/flash.go only."""
import json
from pathlib import Path
import sys
import wave

# -I -S -B: no cwd, PYTHONPATH, user site, .pth scripts or bytecode writes.
sys.path.append(str(Path(__file__).resolve().parent / "packages"))


def check_cpu():
    from importlib.util import find_spec
    from transformers.models.auto.tokenization_auto import tokenizer_class_from_name
    from transformers import Qwen2Tokenizer
    from py3langid.langid import LanguageIdentifier

    if tokenizer_class_from_name("Qwen2Tokenizer") is not Qwen2Tokenizer:
        raise RuntimeError("DiT tokenizer not found")
    for name in ("mlx", "mlx_lm", "mlx_dspark", "acemusic"):
        if find_spec(name) is None:
            raise RuntimeError("Missing Flash module: " + name)


def check():
    check_cpu()
    from acemusic.backend.mlx.audio_decoder import AceMusicFlashAudioDecoder
    from acemusic.backend.mlx.dit import AceMusicFlashDiT
    from acemusic.backend.mlx.lm import AceMusicFlashLoopLM
    from acemusic.lm.flash_loop import Model
    from mlx_dspark.load import load_drafter
    from mlx_lm import load



def planning():
    from acemusic.backend.mlx.lm import AceMusicFlashLoopLM
    from acemusic.options import validate_options

    opts = validate_options(dict(json.loads(Path("request.json").read_text()),
                                 abc=True, music=True, streaming=False,
                                 sampler="ab3", steps=15, cfg_scale=1))
    # No draft checkpoint or persistent server. Force an absolute local path
    # so the loader cannot resolve the model as a Hub identifier.
    lm = AceMusicFlashLoopLM(Path.cwd() / "models/lm-mlx-4bit", None, 0, 0)

    def emit(event, **fields):
        if event != "checkpoint" or not fields["state"].get("lm_complete"):
            return
        state = fields["state"]
        result = dict(seed=opts["seed"], condition=state["condition"],
                      ids=state["music_tokens"], abc=state.get("abc", ""))
        Path("plan.json").write_text(json.dumps(result))

    try:
        lm.run(dict(options=opts, cancel="cancel"), emit)
    finally:
        lm.close()


def rendering():
    from acemusic.backend.mlx.dit import AceMusicFlashDiT

    mx.set_cache_limit(0)
    mx.set_memory_limit(4600 << 20)
    plan = json.loads(Path("plan.json").read_text())
    dit = AceMusicFlashDiT(Path.cwd() / "models/dit")
    mx.clear_cache()
    latent, _ = dit.generate(plan["ids"], plan["condition"], mx.zeros((0, 128)),
                             seed=plan["seed"], redo=0, steps=15, scale=1,
                             sampler="ab3", full_context=True)
    mx.save("latent.npy", latent)


def decoding():
    import numpy as np
    from acemusic.backend.mlx.audio_decoder import AceMusicFlashAudioDecoder

    mx.set_cache_limit(0)
    decoder = AceMusicFlashAudioDecoder(Path.cwd() / "models/decoder")
    audio = np.asarray(decoder.decode(mx.load("latent.npy")), dtype=np.float32)
    # Keep a single stereo gain and leave headroom without clipping over-range
    # float samples. Optional loudness normalization belongs to AudioSmith.
    peak = np.max(np.abs(audio))
    if not np.isfinite(peak) or peak <= 0 or audio.shape[1] != 2:
        raise ValueError("Invalid decoder PCM")
    pcm = np.rint(audio * (32768 * min(1.0, 0.85 / float(peak)))).astype("<i2")
    with wave.open("result.wav", "wb") as out:
        out.setparams((2, 2, 48000, 0, "NONE", "not compressed"))
        out.writeframes(pcm.tobytes())


if __name__ == "__main__":
    if sys.argv[1] == "check-cpu":
        check_cpu()
        sys.exit(0)
    import mlx.core as mx
    {"check": check, "planning": planning, "rendering": rendering,
     "decoding": decoding}[sys.argv[1]]()
