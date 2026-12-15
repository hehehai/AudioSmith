#!/usr/bin/env bash
# Builds the static Metal music generation binaries (ace-lm and ace-synth)
# from ServeurpersoCom/acestep.cpp and stages them into
# resources/darwin-arm64/music/, which mygo dev and mygo build ship inside
# AudioSmith.app/Contents/Resources/music/.
#
# Verified on Apple M4 16 GB (macOS 15+): -DBUILD_SHARED_LIBS=OFF and
# -DGGML_METAL_EMBED_LIBRARY=ON embed all 36 Metal shaders directly into
# ace-lm (~7.5 MB) and ace-synth (~7.7 MB) with zero third-party dylibs.
#
# Usage: scripts/build-music-engine.sh [Release|Debug]
# Env overrides:
#   MUSIC_ENGINE_SRC   Use an existing acestep.cpp source tree instead of cloning.
#   MUSIC_ENGINE_JOBS  Parallel build jobs (default: 6).
set -euo pipefail

CONFIG="${1:-Release}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ACESTEP_REPO="https://github.com/ServeurpersoCom/acestep.cpp.git"
ACESTEP_COMMIT="973517be024ff8b6bbd50e0adc9e308ab2ed71b3"
JOBS="${MUSIC_ENGINE_JOBS:-6}"

SRC="${MUSIC_ENGINE_SRC:-$ROOT/engine/.build/acestep.cpp}"
BUILD_DIR="$SRC/build-metal-$CONFIG"
STAGE="${2:-$ROOT/resources/darwin-arm64/music}"

if [[ "$(uname -s)" != "Darwin" || "$(uname -m)" != "arm64" ]]; then
  echo "build-music-engine.sh targets macOS on Apple silicon (Metal)." >&2
  exit 1
fi

if ! command -v cmake >/dev/null 2>&1; then
  echo "cmake is required (brew install cmake)." >&2
  exit 1
fi

if [[ -n "${MUSIC_ENGINE_SRC:-}" && -f "$SRC/CMakeLists.txt" ]]; then
  echo "using supplied acestep.cpp sources"
elif [[ ! -d "$SRC/.git" ]]; then
  mkdir -p "$(dirname "$SRC")"
  echo "cloning acestep.cpp @ $ACESTEP_COMMIT into ${SRC#$ROOT/}"
  git clone --no-checkout "$ACESTEP_REPO" "$SRC"
  git -C "$SRC" fetch --depth 1 origin "$ACESTEP_COMMIT"
  git -C "$SRC" checkout --detach "$ACESTEP_COMMIT"
  git -C "$SRC" submodule update --init --recursive --depth 1
elif [[ -z "${MUSIC_ENGINE_SRC:-}" ]]; then
  CUR="$(git -C "$SRC" rev-parse HEAD)"
  if [[ "$CUR" != "$ACESTEP_COMMIT" ]]; then
    echo "updating acestep.cpp to $ACESTEP_COMMIT"
    git -C "$SRC" fetch --depth 1 origin "$ACESTEP_COMMIT"
    git -C "$SRC" checkout --detach "$ACESTEP_COMMIT"
    git -C "$SRC" submodule update --init --recursive --depth 1
  fi
fi

# Xcode 26 ships libc++ 20+ where std::from_chars(float) is gated on macOS 26.0,
# so targeting macOS 15.0 must use acestep.cpp's built-in fallback float parser.
python3 - "$SRC/src/pipeline-synth-ops.cpp" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
txt = p.read_text()
old = "#if defined(_LIBCPP_VERSION) && _LIBCPP_VERSION < 200000"
new = "#if defined(__APPLE__) || (defined(_LIBCPP_VERSION) && _LIBCPP_VERSION < 200000)"
if old in txt and new not in txt:
    p.write_text(txt.replace(old, new, 1))
PY

mkdir -p "$BUILD_DIR"
echo "configuring acestep.cpp ($CONFIG, static Metal + BLAS)..."
cmake -S "$SRC" -B "$BUILD_DIR" \
  -DCMAKE_BUILD_TYPE="$CONFIG" \
  -DCMAKE_OSX_DEPLOYMENT_TARGET=15.0 \
  -DBUILD_SHARED_LIBS=OFF \
  -DGGML_METAL=ON \
  -DGGML_METAL_EMBED_LIBRARY=ON \
  -DGGML_BLAS=ON \
  -DGGML_OPENMP=OFF \
  -DGGML_NATIVE=OFF \
  -DGGML_CCACHE=OFF

echo "building ace-lm and ace-synth (-j $JOBS)..."
cmake --build "$BUILD_DIR" --config "$CONFIG" --target ace-lm ace-synth -j "$JOBS"

for bin in ace-lm ace-synth; do
  if [[ ! -x "$BUILD_DIR/$bin" ]]; then
    echo "build failed: missing $BUILD_DIR/$bin" >&2
    exit 1
  fi
done

if [[ -n "${2:-}" ]]; then
  mkdir "$STAGE" # private, fresh staging directory for build-music-resources.sh
else
  rm -rf "$STAGE"
  mkdir -p "$STAGE"
fi
cp "$BUILD_DIR/ace-lm" "$BUILD_DIR/ace-synth" "$STAGE/"
chmod +x "$STAGE/ace-lm" "$STAGE/ace-synth"
{
  echo 'acestep.cpp (using the fallback float parser for macOS 15):'
  cat "$SRC/LICENSE"
  echo 'ggml (including RoPE code, Copyright (c) 2023 Jeffrey Quesnelle and Bowen Peng):'
  cat "$SRC/ggml/LICENSE"
  echo 'yyjson:'
  sed -n '1,/\*\//p' "$SRC/vendor/yyjson/yyjson.h"
  echo 'minimp3:'
  sed -n '/^\/\*/,/\*\//p; /\*\//q' "$SRC/vendor/minimp3/minimp3.h"
} > "$STAGE/NOTICES.txt"

echo "staged $(du -sh "$STAGE" | cut -f1) into ${STAGE#$ROOT/}:"
ls -lh "$STAGE"
