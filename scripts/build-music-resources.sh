#!/usr/bin/env bash
# Apple silicon, Xcode 26 and cmake. Run BEFORE importing signing credentials:
#   scripts/build-music-resources.sh && go tool mygo build -platform darwin/arm64
# Also stage the Swift engine (scripts/build-engine.sh Release) on a fresh tree.
# For offline assembly, MUSIC_ARTIFACTS holds the three URL basenames below,
# FLASH_ARTIFACTS those in build-flash.lock. No models or user Python needed.
set -euo pipefail
[[ $(uname -s)/$(uname -m) == Darwin/arm64 ]] || { echo 'Needs an Apple silicon Mac' >&2; exit 1; }
here=$(cd "$(dirname "$0")" && pwd)
stage="$here/../resources/darwin-arm64"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/as-music.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
# Never pass signing/notarization, updater or upload variables to the build,
# even in release-local.sh. Avoid cached checkouts, build hooks and git config.
clean=(env -i PATH="$PATH" HOME="$tmp" CI="${CI:-}")

extract() {
  local sha=$1 url=$2 dst=$3
  local file="$tmp/${url##*/}"
  if [[ -n ${MUSIC_ARTIFACTS:-} ]]; then
    cp "$MUSIC_ARTIFACTS/${url##*/}" "$file"
  else
    "${clean[@]}" curl -q -fsSL --proto '=https' --retry 4 --connect-timeout 30 --max-time 300 "$url" -o "$file"
  fi
  [[ $(shasum -a 256 "$file" | cut -c1-64) == "$sha" ]] || { echo "Bad checksum for $url" >&2; exit 1; }
  mkdir -p "$dst"
  tar -xzf "$file" --strip-components=1 -C "$dst"
}
# The same acestep.cpp commit as build-music-engine.sh, and its ggml gitlink.
extract 03be6fb9f19caa80a60df2113d275b0cea0fd197f3d2985a3f9cd8d515213613 \
  https://codeload.github.com/ServeurpersoCom/acestep.cpp/tar.gz/973517be024ff8b6bbd50e0adc9e308ab2ed71b3 "$tmp/ace"
extract 5e9c6bc3f06804d437d1ff4cbc5070593de3f3e0a25bd9dd34029e28e94a4c6d \
  https://codeload.github.com/ServeurpersoCom/ggml/tar.gz/ef4555b7aede4467a5de803b103615e0a5f30dd8 "$tmp/ace/ggml"
# install_only_stripped has Python's license but not its dependency notices.
extract edefda057867264524659d0d57e0e2870a865836d03eebfb5e8dbadb960bf242 \
  https://codeload.github.com/astral-sh/python-build-standalone/tar.gz/20261211 "$tmp/pbs"

"${clean[@]}" MUSIC_ENGINE_SRC="$tmp/ace" MUSIC_ENGINE_JOBS="${MUSIC_ENGINE_JOBS:-6}" \
  "$here/build-music-engine.sh" Release "$tmp/music"
rt="$tmp/flash-runtime"
"${clean[@]}" FLASH_ARTIFACTS="${FLASH_ARTIFACTS:-}" "$here/build-flash-runtime.sh" "$rt"
mkdir "$rt/python-licenses"
cp "$tmp/pbs/"LICENSE* "$rt/python-licenses/"
cat > "$rt/NOTICES.txt" <<'EOF'
Python Build Standalone: CPython 3.12, trimmed for embedding (no pip, Tk,
site packages or tests). See lib/python3.12/LICENSE.txt and python-licenses/
(upstream license collection; not all components are used on macOS).
ACE Music V1 Flash inference code only, no weights: ACE-Music-LICENSE.txt.
Package metadata and notices: packages/*.dist-info/. The SentencePiece
(google/sentencepiece) and Tokenizers (huggingface/tokenizers) wheels also
use Apache License 2.0; see ACE-Music-LICENSE.txt for the license text.
EOF

# Relocated smoke test before signing. No arguments: both CLIs print usage
# and exit 1, without loading models or requiring a GPU.
for tool in "$tmp/music/ace-lm" "$tmp/music/ace-synth"; do
  status=0
  out=$("${clean[@]}" "$tool" 2>&1) || status=$?
  [[ $status == 1 && $out == *'Usage:'*'--models '* ]] || { echo "Cannot launch $tool: $out" >&2; exit 1; }
done
"${clean[@]}" "$rt/bin/python3.12" -I -S -B -c 'import sys; from pathlib import Path; assert Path(sys.prefix).resolve() == Path(sys.argv[1]).resolve()' "$rt"

mkdir -p "$stage"
for dir in music flash-runtime; do
  rm -rf "$stage/$dir"
  mv "$tmp/$dir" "$stage/"
done
