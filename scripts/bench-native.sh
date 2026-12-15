#!/usr/bin/env bash
# First frame and idle CPU of a hidden macOS Home window. No installed app,
# engine, service setup or network. Only run in your own GUI login session.
# Usage: scripts/bench-native.sh [samples]    (default: 3 after one warm-up)
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname) == Darwin && $(uname -m) == arm64 && $(stat -f %Su /dev/console) == "$(id -un)" ]] || {
  echo 'needs Apple silicon and a GUI session' >&2; exit 1;
}
count=${1:-3}
[[ $count =~ ^[1-9][0-9]*$ ]] || exit 2
D=$(mktemp -d /tmp/as-native.XXXXXX)
trap 'rm -rf "$D"' EXIT
# Preseed the pinned SQLite dylib once per run, then use the same inode.
sha=6834cd1cf7f48647276144ad5afb669edcd0c6c4ad169eebbc24a1cd1624abdb
cache=Library/Caches/mygo/natives/$sha/libSqlitecore.dylib
mkdir -p "$D/h/tmp" "$D/h/$(dirname "$cache")"
cp "$HOME/$cache" "$D/h/$cache"
[[ $(shasum -a256 "$D/h/$cache" | cut -d' ' -f1) == "$sha" ]] || exit 1
python3 -c 'import json,sys; print(json.dumps({"Replace":{"app/main.go":sys.argv[1]}}))' \
  "$PWD/scripts/bench-native.go.txt" > "$D/overlay.json"
CGO_ENABLED=0 GOMAXPROCS=2 GOPROXY=off GOTOOLCHAIN=local nice -n10 go build -p 1 \
  -ldflags='-s -w' -mod=readonly -overlay="$D/overlay.json" -o "$D/probe" ./app
for ((i=0; i<=count; i++)); do
  echo "sample $i (0 = warm-up)"
  nice -n10 env -i HOME="$D/h" CFFIXED_USER_HOME="$D/h" TMPDIR="$D/h/tmp" \
    PATH=/usr/bin:/bin:/usr/sbin:/sbin LANG=en_US.UTF-8 GOMAXPROCS=2 ACTNOW_FAMILY_DIR="$D/h/family" \
    sandbox-exec -p '(version 1)(allow default)(deny network*)' /usr/bin/time -lp "$D/probe"
done
