#!/bin/bash
# Runs a slow test package in shards (scripts/test-shards.conf): one
# `go test -run` per shard, its tests named from the shard's files, so
# that a change runs only its shard and a full run shows where the time
# goes. The test binary is built once (go's cache) for every shard.
#
#   scripts/test-shards.sh app                # every shard, with times
#   scripts/test-shards.sh app dub studio     # those shards
#   scripts/test-shards.sh app --list         # the shards and their tests
#
# P (default 2) is go test -p; flags after -- go to go test. Bash 3.2
# (macOS's /bin/bash): no associative arrays.
set -euo pipefail
cd "$(dirname "$0")/.."
pkg=${1:?package, as app}
shift
want="" list=0
extra=()
while [ $# -gt 0 ]; do
	case "$1" in
	--list) list=1; shift ;;
	--) shift; extra=("$@"); break ;;
	*) want="$want $1"; shift ;;
	esac
done

# map: "file<TAB>shard" lines, a file in the first shard naming it; the
# files no shard names are the shard "rest".
map=$(mktemp "${TMPDIR:-/tmp}/test-shards.XXXXXX")
trap 'rm -f "$map"' EXIT
names=""
while IFS=$'\t' read -r p name globs; do
	[ "$p" = "$pkg" ] || continue
	names="$names $name"
	for g in $globs; do
		for f in "$pkg"/$g; do
			if [ -e "$f" ] && ! cut -f1 "$map" | grep -qxF "$f"; then
				printf '%s\t%s\n' "$f" "$name" >>"$map"
			fi
		done
	done
done < <(grep -v '^#' scripts/test-shards.conf | grep -v '^$')
names="$names rest"
for f in "$pkg"/*_test.go; do
	if ! cut -f1 "$map" | grep -qxF "$f"; then
		printf '%s\trest\n' "$f" >>"$map"
	fi
done

testsOf() { # the Test functions of shard $1
	awk -F'\t' -v s="$1" '$2 == s {print $1}' "$map" | while read -r f; do
		sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing.T).*/\1/p' "$f"
	done | sort -u
}

[ -n "$want" ] || want=$names
status=0
for name in $want; do
	tests=$(testsOf "$name" | paste -sd'|' -)
	if [ $list = 1 ]; then
		echo "$name ($(testsOf "$name" | grep -c . || true)): ${tests//|/ }"
		continue
	fi
	[ -n "$tests" ] || continue
	start=$(date +%s)
	if go test -p "${P:-2}" -count=1 -run "^($tests)\$" ${extra[@]+"${extra[@]}"} "./$pkg"; then r=ok; else r=FAIL; status=1; fi
	echo "shard $pkg/$name: $r in $(($(date +%s) - start))s" >&2
done
exit $status
