#!/usr/bin/env bash
# Build the relocatable, offline MLX runtime. No package manager, build hooks,
# weight download, or user's Python installation. See docs/music-flash.md.
set -euo pipefail
[[ $(uname -s) == Darwin && $(uname -m) == arm64 ]] || { echo 'Needs an Apple silicon Mac' >&2; exit 1; }
here=$(cd "$(dirname "$0")" && pwd)
out=${1:?usage: scripts/build-flash-runtime.sh NEW_OUTPUT_DIRECTORY}
[[ ! -e $out && ! -L $out ]] || { echo "$out already exists" >&2; exit 1; }
mkdir -p "$(dirname "$out")"
tmp=$(mktemp -d "$(dirname "$out")/.flash.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
rt=$tmp/runtime
lib=$rt/lib/python3.12
pkg=$rt/packages
mkdir -p "$pkg" "$rt/bin" "$rt/lib"
while read -r sha url; do
    artifact=$tmp/${url##*/}
    if [[ -n ${FLASH_ARTIFACTS:-} ]]; then
        cp "$FLASH_ARTIFACTS/${url##*/}" "$artifact"
    else
        curl -q -fsSL --proto '=https' --retry 4 --connect-timeout 30 --max-time 300 "$url" -o "$artifact"
    fi
    [[ $(shasum -a 256 "$artifact" | cut -c1-64) == "$sha" ]] || { echo "Bad checksum for $url" >&2; exit 1; }
    case $url in
        */mlx_vlm-*.whl)
            # DSpark imports only this RoPE implementation for the LM path.
            unzip -qo "$artifact" "mlx_vlm/models/rope_utils.py" "*.dist-info/*" -d "$pkg"
            ;;
        *.whl) unzip -qo "$artifact" -d "$pkg" ;;
        */cpython-*)
            tar -xzf "$artifact" -C "$tmp"
            mv "$tmp/python/bin/python3.12" "$rt/bin/"
            mv "$tmp/python/lib/"{libpython3.12.dylib,python3.12} "$rt/lib/"
            rm -rf "$lib/"{site-packages,ensurepip,idlelib,tkinter,turtledemo,lib-dynload/_tkinter*,config-*,test}
            ;;
        */ACE-Music-V1-Flash/tar.gz/*)
            mkdir "$tmp/ace"
            tar -xzf "$artifact" --strip-components=1 -C "$tmp/ace"
            mv "$tmp/ace/acemusic" "$pkg/"
            mv "$tmp/ace/LICENSE" "$rt/ACE-Music-LICENSE.txt"
            ;;
        *) echo "Unexpected artifact: $url" >&2; exit 1 ;;
    esac
done < "$here/build-flash.lock"
# AutoTokenizer probes every earlier alias of Qwen2Tokenizer, even when
# only Qwen2 weights are present. Keep those and GGUF's tokenizer imports.
for model in "$pkg/transformers/models/"*/; do
    model_name=${model%/}
    case ${model_name##*/} in
        auto|encoder_decoder|qwen2|qwen3_5|gemma|gpt2|llama|t5) ;;
        audioflamingo3|colqwen2|cosmos3_omni|fun_asr_nano|hunyuan_vl|internvl|lighton_ocr|moss_transcribe_diarize|ovis2|qianfan_ocr) ;;
        *) rm -rf "$model" ;;
    esac
done
find "$pkg/numpy" -type d -name tests -prune -exec rm -rf {} +
rm -rf "$pkg/numpy/"{doc,f2py,distutils} "$pkg/acemusic/backend/"{pytorch,cpp}
cp "$here/build-flash-worker.py" "$rt/worker.py"
if [[ -n $(find "$rt" -type l -print -quit) ]]; then echo 'Unexpected symlink in runtime' >&2; exit 1; fi
# Sign every native image before MyGo seals the containing app. The embedded
# interpreter needs neither JIT nor a disable-library-validation entitlement.
identity=${MACOS_SIGNING_IDENTITY:--}
sign_flags=(--timestamp=none)
if [[ "$identity" != - ]]; then sign_flags=(--options runtime --timestamp); fi
find "$rt" -type f \( -name '*.dylib' -o -name '*.so' -o -name 'python3.12' \) -print0 |
while IFS= read -r -d '' bin; do
    codesign --force "${sign_flags[@]}" --sign "$identity" "$bin"
done
# Check imports after trimming and signing, isolated just as at inference.
check=check
if [[ ${CI:-} == true ]]; then
    echo "CI: checking CPU dependencies and tokenizer resolution only; Metal smoke test required on hardware."
    check=check-cpu
fi
env -i PATH=/usr/bin:/bin HOME="$tmp" HF_HUB_OFFLINE=1 "$rt/bin/python3.12" -I -S -B "$rt/worker.py" "$check"
mv "$rt" "$out"
du -sh "$out"
