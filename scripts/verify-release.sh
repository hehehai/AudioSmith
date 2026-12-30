#!/usr/bin/env bash
# Checks what `go tool mygo build` made in build/darwin-arm64: the app and
# audiosmith-engine are signed (and, for a Developer ID build, with the
# hardened runtime, their entitlements and a timestamp), the disk image is
# there, and with --release that Gatekeeper accepts the app, the
# notarization tickets are stapled and the update files were written.
# The release workflow and scripts/release-local.sh run it after the build.
#
#   scripts/verify-release.sh            # any build (ad hoc too)
#   scripts/verify-release.sh --music    # also verify the staged music runtimes
#   scripts/verify-release.sh --release  # a signed, notarized build with updates
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/build/darwin-arm64"
APP="$OUT/AudioSmith.app"
ENGINE="$APP/Contents/Resources/engine/audiosmith-engine"
release=false music=false
case "${1:-}" in
  --release) release=true; music=true ;;
  --music) music=true ;;
  "") ;;
  *) echo "usage: $0 [--music|--release]" >&2; exit 2 ;;
esac
fail() { echo "verify-release: $*" >&2; exit 1; }

version="$(jq -r .version "$ROOT/mygo.json")"
[[ -d "$APP" ]] || fail "no $APP"
[[ -x "$ENGINE" ]] || fail "no audiosmith-engine in the app (run scripts/build-engine.sh first)"
dmg="$OUT/AudioSmith-$version-arm64.dmg" # scripts/dmg-name.sh named it
[[ -f "$dmg" ]] || fail "no disk image ${dmg#$ROOT/}"

codesign --verify --deep --strict --verbose=2 "$APP" 2>&1 | tail -2
app_team=""
for code in "$APP" "$ENGINE"; do
  info="$(codesign -dvv "$code" 2>&1)"
  name="${code#$OUT/}"
  if grep -q "^Signature=adhoc" <<< "$info"; then
    if $release || { $music && [[ ${MACOS_SIGNING_IDENTITY:--} != - ]]; }; then
      fail "$name is signed ad hoc"
    fi
    echo "$name: ad hoc"
    continue
  fi
  grep -q "Authority=Developer ID Application" <<< "$info" || fail "$name is not signed with a Developer ID"
  grep -Eq "flags=.*runtime" <<< "$info" || fail "$name lacks the hardened runtime"
  grep -q "^Timestamp=" <<< "$info" || fail "$name has no secure timestamp"
  if [[ "$code" == "$APP" ]]; then
    app_team="$(sed -n 's/^TeamIdentifier=//p' <<< "$info" | head -n 1)"
  fi
  ents="$(codesign -d --entitlements - --xml "$code" 2> /dev/null || true)"
  grep -q "com.apple.security.device.audio-input" <<< "$ents" || fail "$name lacks com.apple.security.device.audio-input"
  echo "$name: $(grep -m1 "^Authority=" <<< "$info" | cut -d= -f2), hardened runtime, microphone entitlement"
done

if $music; then
  # Use a host interpreter, never the app's own Python with a signing
  # keychain still available. MyGo signed each nested image before the app.
  env -i PATH="$PATH" python3 -I -S -B "$ROOT/scripts/verify-music-resources.py" "$APP"
fi

NEUTTS_DIR="$APP/Contents/Resources/neutts"
NEUTTS_BIN="$NEUTTS_DIR/audiosmith-neutts"
if $music || $release || [[ -e "$NEUTTS_BIN" || -d "$NEUTTS_DIR" ]]; then
  [[ -d "$NEUTTS_DIR" && ! -L "$NEUTTS_DIR" ]] || fail "no Contents/Resources/neutts directory in the app (run scripts/build-neutts.sh first)"
  [[ -x "$NEUTTS_BIN" && ! -L "$NEUTTS_BIN" ]] || fail "no Contents/Resources/neutts/audiosmith-neutts in the app (run scripts/build-neutts.sh first)"
  lipo "$NEUTTS_BIN" -verify_arch arm64 || fail "audiosmith-neutts is not arm64"
  codesign --verify --strict "$NEUTTS_BIN" || fail "audiosmith-neutts failed codesign --verify"
  ninfo="$(codesign -dvv "$NEUTTS_BIN" 2>&1)"
  nname="${NEUTTS_BIN#$OUT/}"
  if grep -q "^Signature=adhoc" <<< "$ninfo"; then
    if $release || { $music && [[ ${MACOS_SIGNING_IDENTITY:--} != - ]]; }; then
      fail "$nname is signed ad hoc"
    fi
    echo "$nname: ad hoc"
  else
    grep -q "Authority=Developer ID Application" <<< "$ninfo" || fail "$nname is not signed with a Developer ID"
    grep -Eq "flags=.*runtime" <<< "$ninfo" || fail "$nname lacks the hardened runtime"
    grep -q "^Timestamp=" <<< "$ninfo" || fail "$nname has no secure timestamp"
    if $release; then
      nteam="$(sed -n 's/^TeamIdentifier=//p' <<< "$ninfo" | head -n 1)"
      [[ -n "$nteam" && "$nteam" != "not set" ]] || fail "$nname has no TeamIdentifier"
      if [[ -n "$app_team" && "$nteam" != "$app_team" ]]; then
        fail "$nname TeamIdentifier ($nteam) does not match app ($app_team)"
      fi
      if [[ -n "${APPLE_TEAM_ID:-}" && "$nteam" != "$APPLE_TEAM_ID" ]]; then
        fail "$nname TeamIdentifier ($nteam) does not match APPLE_TEAM_ID ($APPLE_TEAM_ID)"
      fi
    fi
    echo "$nname: $(grep -m1 "^Authority=" <<< "$ninfo" | cut -d= -f2), hardened runtime"
  fi
  while IFS= read -r dep; do
    dep="${dep#"${dep%%[![:space:]]*}"}"
    dep="${dep%% *}"
    [[ -z "$dep" ]] && continue
    if [[ "$dep" != /usr/lib/* && "$dep" != /System/Library/* ]]; then
      fail "$nname links non-system library $dep"
    fi
  done < <(otool -L "$NEUTTS_BIN" | tail -n +2)
  if [[ -n "$(find "$NEUTTS_DIR" -type l -print -quit)" ]]; then
    fail "$nname package contains unexpected symlink"
  fi
  [[ -d "$NEUTTS_DIR/neutts-data" && -s "$NEUTTS_DIR/neutts-data/base/acronyms.txt" && -s "$NEUTTS_DIR/neutts-data/zh_g2p.bin" ]] || \
    fail "missing or incomplete Contents/Resources/neutts/neutts-data/"
  [[ -d "$NEUTTS_DIR/neutts-data/japanese" && -n "$(find "$NEUTTS_DIR/neutts-data/japanese" -type f -size +0c -print -quit)" ]] || \
    fail "missing Japanese dictionary in Contents/Resources/neutts/neutts-data/japanese/"
  [[ -s "$NEUTTS_DIR/LICENSE" ]] || fail "missing Contents/Resources/neutts/LICENSE"
  [[ -s "$NEUTTS_DIR/THIRD_PARTY_NOTICES.md" ]] || fail "missing Contents/Resources/neutts/THIRD_PARTY_NOTICES.md"
  [[ -d "$NEUTTS_DIR/licenses" ]] || fail "missing Contents/Resources/neutts/licenses/"
  [[ -s "$NEUTTS_DIR/MODIFICATIONS.txt" ]] || fail "missing Contents/Resources/neutts/MODIFICATIONS.txt"
  nmatches="$(LC_ALL=C strings "$NEUTTS_BIN" | grep -Ei 'supabase\.co|neutts-telemetry' || true)"
  if [[ -n "$nmatches" ]]; then
    fail "$nname contains forbidden telemetry strings"
  fi
  echo "$nname: zero telemetry, neutts-data and notices present"
fi

if $release; then
  spctl --assess --type execute --verbose=2 "$APP" 2>&1 | tail -2
  spctl --assess --type execute "$APP" || fail "Gatekeeper rejects the app"
  xcrun stapler validate "$dmg" > /dev/null || fail "the disk image has no stapled ticket"
  xcrun stapler validate "$APP" > /dev/null || fail "the app has no stapled ticket"
  [[ -f "$OUT/update-darwin-arm64.json" ]] || fail "no update manifest (MYGO_UPDATER_PRIVATE_KEY and the updates section)"
  [[ -f "$OUT/audiosmith-$version-darwin-arm64.tar.gz" ]] || fail "no update archive"
  jq -e --arg v "$version" '.version == $v' "$OUT/update-darwin-arm64.json" > /dev/null || fail "the manifest is not of $version"
  echo "notarized and stapled; update manifest of $version:"
  jq '{version, date, url, size, deltas: [.deltas[]?.from]}' "$OUT/update-darwin-arm64.json"
fi
ls -la "$OUT" | grep -v "^total"
echo "verify-release: ok"
