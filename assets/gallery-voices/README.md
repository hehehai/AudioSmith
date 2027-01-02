# Curated voices' bundled clips

Discover voices' designed voices (internal/gallery/data/curated.json) ship
two clips each, Ogg Vorbis, mono 24 kHz:

- `<id>.ref.ogg`: the voice's reference (10–15 s), the best of several
  takes on Qwen3-TTS 1.7B VoiceDesign that says its text (Qwen3-ASR);
  "Use voice" saves it as the voice's reference, with the text in
  curated.json.
- `<id>.preview.ogg`: the voice's preview line, cloned from that reference
  on Qwen3-TTS 1.7B Base, as the Studio would make it.

The seven Japanese voices of thread #172 (curated.json's `designModel`:
`irodori-tts-v4.1-small-mf-8bit`) were made on Irodori-TTS v4.1 instead:
the reference designed from the voice's Japanese caption saying one of its
own texts (app/e2e_curated_ja_test.go), the best of four seeds by what
Qwen3-ASR heard (kana error rate), and the preview cloned from it on the
same model, the recommended Japanese model of the Studio.

Made by `scripts/make-curated-voices.sh` and `scripts/fetch-recorded-refs.py`
(threads #94, #172, #261, #262, #263, #264, #265, #317). The four lively Chinese
podcast voices of thread #317 (`podcast-host-f`, `witty-guest-f`, `upbeat-host-m`,
`genial-guest-m`) were designed on Qwen3-TTS 1.7B VoiceDesign (Apache-2.0) with
fast conversational pacing and high pitch dynamics, cleaned (`highpass=f=80`,
trimmed, `-18 LUFS` 24 kHz mono), verified on SoulX-Podcast 1.7B for natural
mid-sentence laughter and non-verbal cues, and preview-cloned on Qwen3-TTS 1.7B
Base. Entries with a `source` field in
`curated.json` (Spanish, French & German voices derived from CML-TTS
CC-BY-4.0, German `thorsten-studio` derived from Thorsten-Voice CC0-1.0, and
Korean `hanok-tutor` derived from Zeroth-Korean CC-BY-4.0) ship a cleaned
open-source human speech reference clip (`highpass=f=80`, silence trimmed,
`-18 LUFS` 24 kHz mono, with optional light denoise for 16 kHz sources) and
a preview cloned from it with Qwen3-TTS 1.7B Base; all other entries are
synthetic speech of no real person or character (Qwen3-TTS is Apache-2.0,
Irodori-TTS MIT with its author's terms; see NOTICE and
THIRD-PARTY-NOTICES.txt).
