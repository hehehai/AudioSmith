# `audiosmith-neutts` Helper

Standalone, zero-telemetry JSON-lines daemon wrapping Neuphonic's NeuTTS Mini 1 C runtime (`neutts.h`) for AudioSmith.

## Process & Licensing Boundary

- Built as a separate standalone executable (`audiosmith-neutts`) staged into `resources/darwin-arm64/neutts/` and packaged inside `AudioSmith.app/Contents/Resources/neutts/` alongside `neutts-data/` and upstream notices (`LICENSE`, `THIRD_PARTY_NOTICES.md`, `licenses/`, `MODIFICATIONS.txt`).
- **Not linked** into AudioSmith's AGPL-3.0 Go application or Swift `audiosmith-engine`. AudioSmith communicates with it exclusively over `stdin`/`stdout` JSON lines (diagnostics go to `stderr`).
- Upstream NeuTTS runtime is licensed under the **NeuTTS Open License v1.1** (`third_party/licenses/texts/NeuTTS-Open-License-1.1.txt`).

## Zero-Telemetry Build Guarantees

1. **Compile-time disable**: `CMakeLists.txt` forces `-DNEUTTS_TELEMETRY_DEFAULT=-1`, `-DNEUTTS_TELEMETRY_URL=""`, `-DNEUTTS_CLI=OFF`, `-DNEUTTS_CHINESE=ON`, and `-DNEUTTS_JAPANESE=ON`, and excludes Apple's Objective-C uploader (`src/telemetry_apple.m`), replacing its entry point with a no-op stub (`telemetry_stub.c`).
2. **Post-build binary gate**: `scripts/build-neutts.sh` and `scripts/verify-release.sh` run `strings` on `audiosmith-neutts` and fail if `supabase.co` or `neutts-telemetry` appears anywhere in the binary.
3. **Runtime self-check**: `main.cpp` refuses to start or answer `hello` unless `neutts_telemetry_enabled() == 0` and `neutts_telemetry_url()` is empty, and explicitly sets `opt.telemetry = 0` on every `neutts_model_open` call.

## Protocol (JSON Lines on `stdin` / `stdout`)

Each request is a single JSON object line (`{"id": ..., "method": "...", "params": {...}}`, or top-level fields). Responses and streaming events are single JSON lines flushed immediately to `stdout`.

| Method | Purpose |
| --- | --- |
| `hello` | Self-checks telemetry is disabled and returns `{"version","sampleRate":24000,"telemetryEnabled":false,"telemetryUrl":""}`. |
| `synthesize` | Synthesizes UTF-8 `text` using resident `modelDir` (with background Neural Engine loading), built-in `voice` (resolving `voices.json` and `replaced_by`) or cloned `refAudio`+`refText` (cached `.mtv` in `cacheDir`). Supports 80 ms PCM16LE base64 `chunk` streaming events (`stream: true`), source-mapped written-text word timings (`words: true`), and atomic 16-bit 24 kHz mono WAV output (`output`). |
| `unload` | Closes cached voices and the loaded model to release memory. |
| `shutdown` | Unloads resources, replies `{}`, and exits with code `0`. |

## Building

Run on Apple silicon macOS before importing signing credentials:

```bash
scripts/build-neutts.sh
```
