#!/usr/bin/env bash
# One part of the tests of internal/app: test-app.sh <part> <parts> [flags of go test -c]. Neighbours in a file are alike in length, so each goes to another part.
set -euo pipefail
part="$1" parts="$2"
shift 2
((part >= 1 && part <= parts)) || { echo "test-app: part $part of $parts" >&2; exit 2; }
cd "$(dirname "$0")/../internal/app"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
"${GO:-go}" test -c "$@" -o "$tmp/app.test" .
"$tmp/app.test" -test.list '.*' >"$tmp/all"
mine="$(awk -v part="$part" -v parts="$parts" '/^(Test|Example|Fuzz)/ && NR % parts == part - 1 { printf "%s%s", sep, $0; sep = "|" }' "$tmp/all")"
[ -n "$mine" ] || { echo "test-app: nothing in part $part of $parts" >&2; exit 1; }
echo "part $part of $parts: $(tr '|' '\n' <<<"$mine" | wc -l | tr -d ' ') of $(wc -l <"$tmp/all" | tr -d ' ') tests"
"$tmp/app.test" -test.timeout 10m -test.run "^($mine)\$"
