#!/bin/bash
# Runs the tests of the packages a change can affect, not the whole suite
# (RULES: only the packages a change touches; the whole suite once, before
# a merge or a release).
#
#   scripts/test-changed.sh                 # changes since the base
#   scripts/test-changed.sh --list          # only print the packages
#   scripts/test-changed.sh --direct        # only the changed packages, not their dependents
#   scripts/test-changed.sh --base HEAD~1   # changes since another commit
#   scripts/test-changed.sh -- -race -run X # more go test flags after --
#   scripts/test-changed.sh --shard 2/3     # the second third of each package's tests
#   scripts/test-changed.sh --pkgs ./internal/session/... # these packages, not the change's
#
# The change is the commits since the base, the staged and unstaged edits
# and the untracked files. The base is where the branch left origin/main
# (or main). A package is affected when one of its files changed, or when
# its test binary (the package, its tests and all they import) depends on
# a changed package (go list -test). go.mod and go.sum (but not a local
# replace line alone), third_party/, internal/archtest and this script
# mean the whole suite. A changed non-Go file counts for the package of
# its directory or the nearest one above it (testdata, locales).
# Documents, the other scripts, engine/ (the Swift engine:
# scripts/test-engine.sh) and assets count for nothing.
# internal/archtest always runs, and internal/i18n whenever a non-test Go
# file changed (TestKeyParity scans every package's sources).
#
# ./app (the views, a few minutes) is the slow one: scripts/test-shards.sh
# runs it by topic (scripts/test-shards.conf), and --shard i/n splits every
# package's tests in n.
#
# go test runs under nice with -p 2 (the Mac is shared). Bash 3.2 (the
# Mac's /bin/bash): no mapfile, no associative arrays.
set -euo pipefail
cd "$(dirname "$0")/.."
lines() { # lines NAME: the lines of stdin into the array NAME
	local _l _a=()
	while IFS= read -r _l; do [ -n "$_l" ] && _a+=("$_l"); done
	eval "$1=(\${_a[@]+\"\${_a[@]}\"})"
}

base="" list=false direct=false extra=() shard="" only=()
while [ $# -gt 0 ]; do
	case "$1" in
	--base) base="$2"; shift 2 ;;
	--list) list=true; shift ;;
	--direct) direct=true; shift ;;
	--shard) shard="$2"; shift 2 ;;
	--pkgs) only+=("$2"); shift 2 ;;
	--) shift; extra=("$@"); break ;;
	-h | --help) sed -n '2,/^set -e/{/^set -e/d;s/^# \{0,1\}//;p}' "$0"; exit 0 ;;
	*) echo "unknown flag $1 (go test flags go after --)" >&2; exit 2 ;;
	esac
done
if [ -z "$base" ]; then
	base=$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main 2>/dev/null || git rev-parse HEAD~1)
fi

mod=$(go list -m)
files=()
if [ ${#only[@]} -eq 0 ]; then
	lines files < <({
		git diff --name-only "$base"
		git diff --name-only --cached
		git ls-files --others --exclude-standard
	} | sort -u)
	if [ ${#files[@]} -eq 0 ]; then
		echo "nothing changed since $(git rev-parse --short "$base")" >&2
		exit 0
	fi
fi

# go.mod changed by more than its replace lines (a Mac pointing MyGo at a
# checkout), or go.sum, means the whole suite.
modChanged() {
	! git diff --quiet "$base" -- go.sum ||
		! diff <(git show "$base:go.mod" | grep -v '=>') <(grep -v '=>' go.mod) >/dev/null
}

full=false gosrc=false
dirs=""
for f in ${files[@]+"${files[@]}"}; do
	case "$f" in
	*_test.go) ;;
	*.go) gosrc=true ;;
	esac
	case "$f" in
	go.mod | go.sum) if modChanged; then full=true; fi ;;
	third_party/* | internal/archtest/* | scripts/test-changed.sh) full=true ;;
	*.md | docs/* | scripts/* | engine/* | .github/* | .agents/* | assets/* | LICENSES/* | NOTICE | THIRD-PARTY-NOTICES.txt | *.plist) ;;
	*)
		d=$(dirname "$f")
		while [ "$d" != "." ] && ! compgen -G "$d/*.go" >/dev/null; do d=$(dirname "$d"); done
		dirs="$dirs$d"$'\n'
		;;
	esac
done

if [ ${#only[@]} -gt 0 ]; then
	lines pkgs < <(go list "${only[@]}")
elif $full; then
	pkgs=(./...)
else
	changed=()
	while IFS= read -r d; do
		[ -n "$d" ] || continue
		if [ "$d" = . ]; then changed+=("$mod"); else changed+=("$mod/$d"); fi
	done <<<"$(printf '%s' "$dirs" | sort -u)"
	if $direct; then
		pkgs=(${changed[@]+"${changed[@]}"})
	else
		# One line a package and a test binary: "pkg [pkg.test]|dep dep …".
		graph=$(go list -test -f '{{.ImportPath}}|{{join .Deps " "}}' ./...)
		lines pkgs < <(awk -F'|' -v want="${changed[*]-}" '
			BEGIN { n = split(want, w, " "); for (i = 1; i <= n; i++) c[w[i]] = 1 }
			{
				split($1, head, " "); p = head[1]; sub(/\.test$/, "", p)
				if (p ~ /_test$/) next
				hit = (p in c)
				if (!hit) { m = split($2, d, " "); for (i = 1; i <= m; i++) if (d[i] in c) { hit = 1; break } }
				if (hit) print p
			}' <<<"$graph" | sort -u)
	fi
	pkgs+=("$mod/internal/archtest")
	if $gosrc; then pkgs+=("$mod/internal/i18n"); fi
	lines pkgs < <(printf '%s\n' "${pkgs[@]}" | sort -u)
fi

if $list; then
	printf '%s\n' "${pkgs[@]}"
	exit 0
fi
if [ -n "$shard" ]; then
	si=${shard%/*} sn=${shard#*/}
	if ! [ "$si" -ge 1 ] 2>/dev/null || ! [ "$si" -le "$sn" ] 2>/dev/null; then
		echo "--shard wants i/n, 1 <= i <= n" >&2
		exit 2
	fi
	rc=0
	for p in "${pkgs[@]}"; do
		lines names < <(go test -list '^Test' "$p" 2>/dev/null | grep '^Test' || true)
		pick=() i=0
		for n in ${names[@]+"${names[@]}"}; do
			if [ $((i % sn)) -eq $((si - 1)) ]; then pick+=("$n"); fi
			i=$((i + 1))
		done
		[ ${#pick[@]} -gt 0 ] || continue
		re="^($(IFS='|'; echo "${pick[*]}"))\$"
		echo "shard $shard: $p (${#pick[@]} of $i tests)" >&2
		nice -n 10 go test -count=1 ${extra[@]+"${extra[@]}"} -run "$re" "$p" || rc=1
	done
	exit $rc
fi
echo "testing ${#pkgs[@]} package(s) changed since $(git rev-parse --short "$base")" >&2
exec nice -n 10 go test -count=1 -p 2 ${extra[@]+"${extra[@]}"} "${pkgs[@]}"
