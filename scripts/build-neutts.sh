#!/usr/bin/env bash
# Builds the standalone, zero-telemetry NeuTTS Mini 1 helper daemon
# (audiosmith-neutts) and stages it with neutts-data/ and upstream notices into
# resources/darwin-arm64/neutts/, which `mygo build` signs and ships inside
# AudioSmith.app/Contents/Resources/neutts/.
#
# Apple silicon macOS, Xcode 26 and cmake. Run BEFORE importing signing
# credentials:
#   scripts/build-neutts.sh && go tool mygo build -platform darwin/arm64
#
# For offline assembly, NEUTTS_ARTIFACTS holds the pinned archive basenames
# below (and optionally icu4c-78.3-sources.tgz and pyopenjtalk-0.4.1.tar.gz).
set -euo pipefail

[[ $(uname -s)/$(uname -m) == Darwin/arm64 ]] || { echo 'Needs an Apple silicon Mac' >&2; exit 1; }
command -v cmake >/dev/null 2>&1 || { echo 'cmake is required (brew install cmake)' >&2; exit 1; }

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
stage="$root/resources/darwin-arm64"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/as-neutts.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT

# Never pass signing/notarization, updater or upload variables to the build.
clean=(env -i PATH="$PATH" HOME="$tmp" CI="${CI:-}")
for env_var in DEVELOPER_DIR HTTP_PROXY HTTPS_PROXY ALL_PROXY NO_PROXY http_proxy https_proxy all_proxy no_proxy; do
  if [[ -n ${!env_var:-} ]]; then
    clean+=("${env_var}=${!env_var}")
  fi
done

NEUTTS_COMMIT="dfd1c3c88297c190f69ca6b7f7b3431373a211fa"
NEUTTS_SHA256="d8c2c17e17c9654a75598278c92441dec6032494f749dca22ce5856e055ca622"
NEUTTS_URL="https://codeload.github.com/neuphonic/neutts/tar.gz/${NEUTTS_COMMIT}"

GGML_COMMIT="d9fe7bff3d2bf4d077e25c654486d02c321734aa"
GGML_SHA256="e75d2393c50ff10cdce96a0843d05b1ff85cde19376f0cd1a96c4bcf0545aab6"
GGML_URL="https://codeload.github.com/ggml-org/ggml/tar.gz/${GGML_COMMIT}"

extract() {
  local sha=$1 url=$2 dst=$3
  local base="${url##*/}"
  local file="$tmp/$base"
  if [[ -n ${NEUTTS_ARTIFACTS:-} ]]; then
    cp "$NEUTTS_ARTIFACTS/$base" "$file"
  else
    "${clean[@]}" curl -q -fsSL --proto '=https' --retry 4 --connect-timeout 30 --max-time 300 "$url" -o "$file"
  fi
  [[ $(shasum -a 256 "$file" | cut -c1-64) == "$sha" ]] || { echo "Bad checksum for $url" >&2; exit 1; }
  mkdir -p "$dst"
  tar -xzf "$file" --strip-components=1 -C "$dst"
}

extract "$NEUTTS_SHA256" "$NEUTTS_URL" "$tmp/neutts"
extract "$GGML_SHA256" "$GGML_URL" "$tmp/neutts/runtime/third_party/ggml"

# Optional offline FetchContent sources when provided in NEUTTS_ARTIFACTS.
extra_cmake=()
if [[ -n ${NEUTTS_ARTIFACTS:-} && -f "$NEUTTS_ARTIFACTS/icu4c-78.3-sources.tgz" ]]; then
  icu_sha="3a2e7a47604ba702f345878308e6fefeca612ee895cf4a5f222e7955fabfe0c0"
  [[ $(shasum -a 256 "$NEUTTS_ARTIFACTS/icu4c-78.3-sources.tgz" | cut -c1-64) == "$icu_sha" ]] || {
    echo "Bad checksum for icu4c-78.3-sources.tgz" >&2; exit 1
  }
  mkdir -p "$tmp/icu-src"
  tar -xzf "$NEUTTS_ARTIFACTS/icu4c-78.3-sources.tgz" --strip-components=1 -C "$tmp/icu-src"
  extra_cmake+=(-DFETCHCONTENT_SOURCE_DIR_NEUTTS_ICU="$tmp/icu-src")
fi
if [[ -n ${NEUTTS_ARTIFACTS:-} && -f "$NEUTTS_ARTIFACTS/pyopenjtalk-0.4.1.tar.gz" ]]; then
  ojt_sha="d5ada46f7fc2b52c1c79c273eb9668ff6ad7ab276a8db9d8be119ef93440f0dc"
  [[ $(shasum -a 256 "$NEUTTS_ARTIFACTS/pyopenjtalk-0.4.1.tar.gz" | cut -c1-64) == "$ojt_sha" ]] || {
    echo "Bad checksum for pyopenjtalk-0.4.1.tar.gz" >&2; exit 1
  }
  mkdir -p "$tmp/pyopenjtalk-src"
  tar -xzf "$NEUTTS_ARTIFACTS/pyopenjtalk-0.4.1.tar.gz" --strip-components=1 -C "$tmp/pyopenjtalk-src"
  extra_cmake+=(-DFETCHCONTENT_SOURCE_DIR_NEUTTS_PYOPENJTALK="$tmp/pyopenjtalk-src")
fi

jobs="${NEUTTS_JOBS:-6}"
echo "build-neutts: configuring zero-telemetry audiosmith-neutts (Release, macOS 15.0 arm64)..."
"${clean[@]}" cmake -S "$root/neutts-helper" -B "$tmp/build" \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_OSX_DEPLOYMENT_TARGET=15.0 \
  -DNEUTTS_RUNTIME_DIR="$tmp/neutts/runtime" \
  -DNEUTTS_TELEMETRY_DEFAULT=-1 \
  -DNEUTTS_TELEMETRY_URL="" \
  -DNEUTTS_CHINESE=ON \
  -DNEUTTS_JAPANESE=ON \
  -DNEUTTS_CLI=OFF \
  -DNEUTTS_SHARED=OFF \
  -DNEUTTS_TESTS=OFF \
  -DNEUTTS_OFFICIAL_BUILD=OFF \
  ${extra_cmake[@]+"${extra_cmake[@]}"}

echo "build-neutts: compiling audiosmith-neutts (-j $jobs)..."
"${clean[@]}" cmake --build "$tmp/build" --config Release --target audiosmith-neutts -j "$jobs"

bin="$tmp/build/audiosmith-neutts"
[[ -x "$bin" ]] || { echo "build-neutts: missing built binary $bin" >&2; exit 1; }
[[ -d "$tmp/build/neutts-data" ]] || { echo "build-neutts: missing neutts-data directory" >&2; exit 1; }

# Assemble complete staging package before running gates.
pkg="$tmp/neutts-stage"
mkdir -p "$pkg"
cp "$bin" "$pkg/audiosmith-neutts"
chmod +x "$pkg/audiosmith-neutts"
cp -R "$tmp/build/neutts-data" "$pkg/neutts-data"
cp "$tmp/neutts/runtime/LICENSE" "$pkg/LICENSE"
cp "$tmp/neutts/runtime/THIRD_PARTY_NOTICES.md" "$pkg/THIRD_PARTY_NOTICES.md"
cp -R "$tmp/neutts/runtime/licenses" "$pkg/licenses"

cat > "$pkg/MODIFICATIONS.txt" <<EOF
audiosmith-neutts (standalone NeuTTS Mini 1 helper for AudioSmith)

Upstream sources (unmodified):
- neuphonic/neutts @ ${NEUTTS_COMMIT} (sha256: ${NEUTTS_SHA256})
- ggml-org/ggml    @ ${GGML_COMMIT} (sha256: ${GGML_SHA256})

Build & packaging modifications by AudioSmith:
1. Built as a separate standalone executable (neutts-helper/main.cpp)
   communicating with AudioSmith solely via stdin/stdout JSON lines. It is not
   linked into AudioSmith's AGPL-3.0 Go binary or Swift audiosmith-engine.
2. Telemetry is permanently disabled at compile time:
   -DNEUTTS_TELEMETRY_DEFAULT=-1 -DNEUTTS_TELEMETRY_URL=""
   -DNEUTTS_OFFICIAL_BUILD=OFF
   Additionally, neutts-helper/CMakeLists.txt excludes upstream's Apple
   Objective-C telemetry uploader (src/telemetry_apple.m) from the static
   neutts target and replaces nt_telemetry_platform_start with a no-op stub
   (neutts-helper/telemetry_stub.c).
3. Built with Chinese and Japanese text front-ends enabled
   (-DNEUTTS_CHINESE=ON -DNEUTTS_JAPANESE=ON) and upstream CLI disabled
   (-DNEUTTS_CLI=OFF).
EOF

# Gate 1: Architecture, system-library-only linkage, and zero telemetry strings.
lipo "$pkg/audiosmith-neutts" -verify_arch arm64
while IFS= read -r dep; do
  dep="${dep#"${dep%%[![:space:]]*}"}"
  dep="${dep%% *}"
  [[ -z "$dep" ]] && continue
  if [[ "$dep" != /usr/lib/* && "$dep" != /System/Library/* ]]; then
    echo "build-neutts: unexpected non-system library dependency: $dep" >&2
    exit 1
  fi
done < <(otool -L "$pkg/audiosmith-neutts" | tail -n +2)

matches="$(LC_ALL=C strings "$pkg/audiosmith-neutts" | grep -Ei 'supabase\.co|neutts-telemetry' || true)"
if [[ -n "$matches" ]]; then
  echo "build-neutts: FAIL: forbidden telemetry string found in audiosmith-neutts" >&2
  exit 1
fi

# Gate 2: Relocated smoke test (hello + shutdown) under clean environment.
"${clean[@]}" python3 -I -S -B - "$pkg/audiosmith-neutts" <<'PY'
import json, subprocess, sys

bin_path = sys.argv[1]
payload = '{"id":1,"method":"hello"}\n{"id":2,"method":"shutdown"}\n'
proc = subprocess.run(
    [bin_path],
    input=payload,
    stdout=subprocess.PIPE,
    stderr=subprocess.PIPE,
    text=True,
    timeout=30,
)
if proc.returncode != 0:
    sys.exit(f"smoke test exited {proc.returncode}; stderr={proc.stderr!r}; stdout={proc.stdout!r}")
lines = [ln for ln in proc.stdout.splitlines() if ln.strip()]
if len(lines) != 2:
    sys.exit(f"expected 2 JSON lines, got {len(lines)}: {lines!r}")
hello = json.loads(lines[0])
shut = json.loads(lines[1])
res = hello.get("result") or {}
assert hello.get("id") == 1, f"bad hello id: {hello!r}"
assert res.get("telemetryEnabled") is False, f"telemetryEnabled not false: {hello!r}"
assert res.get("telemetryUrl") == "", f"telemetryUrl not empty: {hello!r}"
assert res.get("sampleRate") == 24000, f"sampleRate not 24000: {hello!r}"
assert isinstance(res.get("version"), str) and res["version"], f"missing version: {hello!r}"
assert shut.get("id") == 2 and shut.get("result") == {}, f"bad shutdown reply: {shut!r}"
print(f"build-neutts: smoke ok (version={res['version']}, sampleRate=24000, telemetryEnabled=false)")
PY

# Gate 3: Required data files, upstream notices, and no symlinks.
for req in \
  "$pkg/audiosmith-neutts" \
  "$pkg/neutts-data/base/acronyms.txt" \
  "$pkg/neutts-data/zh_g2p.bin" \
  "$pkg/LICENSE" \
  "$pkg/THIRD_PARTY_NOTICES.md" \
  "$pkg/MODIFICATIONS.txt"; do
  [[ -s "$req" && ! -L "$req" ]] || { echo "build-neutts: missing or empty $req" >&2; exit 1; }
done
[[ -d "$pkg/licenses" && ! -L "$pkg/licenses" ]] || { echo "build-neutts: missing licenses/" >&2; exit 1; }
[[ -d "$pkg/neutts-data/japanese" && ! -L "$pkg/neutts-data/japanese" ]] || { echo "build-neutts: missing neutts-data/japanese/" >&2; exit 1; }
[[ -n "$(find "$pkg/neutts-data/japanese" -type f -size +0c -print -quit)" ]] || { echo "build-neutts: missing Japanese dictionary files in neutts-data/japanese/" >&2; exit 1; }
if [[ -n "$(find "$pkg" -type l -print -quit)" ]]; then
  echo "build-neutts: unexpected symlink in staged neutts package" >&2
  exit 1
fi

mkdir -p "$stage"
rm -rf "$stage/neutts"
mv "$pkg" "$stage/neutts"
echo "build-neutts: staged $(du -sh "$stage/neutts" | cut -f1) into ${stage#$root/}/neutts"
