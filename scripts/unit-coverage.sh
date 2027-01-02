#!/usr/bin/env bash
# Runs every unit test and checks that the functions in unit-coverage.txt are
# still covered in full. Those are the functions that text, dates, money, and
# rules pass through and that need no database; the handlers that read and
# write databases are covered by tests/integration.
#
#   scripts/unit-coverage.sh           # test, then check the list
#   scripts/unit-coverage.sh -update   # test, then rewrite the list
#
# Each line of the list is a file, a function, and how many functions of that
# name the file has at 100% (methods of several types share a name). The list
# only grows: a function leaves it only when it is deleted or renamed.
set -euo pipefail
cd "$(dirname "$0")/.."
[ "${OPENXCMS_ENV:-}" = DEV ] || { echo "Set OPENXCMS_ENV=DEV to run the tests." >&2; exit 1; }
list=scripts/unit-coverage.txt
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

go test -coverpkg=./internal/...,./ui/... -coverprofile="$tmp/cover.out" ./internal/... ./ui/... ./cmd/... > "$tmp/test.log" 2>&1 ||
  { grep -v 'coverage:\|no test files' "$tmp/test.log" >&2; exit 1; }
go tool cover -func="$tmp/cover.out" > "$tmp/func.txt"
awk '$3 == "100.0%" && $1 != "total:" { split($1, at, ":"); sub(/^openxcms\//, "", at[1]); n[at[1] " " $2]++ }
     END { for (f in n) print f, n[f] }' "$tmp/func.txt" | LC_ALL=C sort > "$tmp/full.txt"
tail -1 "$tmp/func.txt"

if [ "${1:-}" = -update ]; then
  cp "$tmp/full.txt" "$list"
  echo "$(wc -l < "$list") lines written to $list"
  exit
fi
awk 'NR == FNR { have[$1 " " $2] = $3; next } have[$1 " " $2] + 0 < $3 { print "  " $1 " " $2; bad = 1 } END { exit bad }' \
  "$tmp/full.txt" "$list" > "$tmp/lost.txt" ||
  { echo "No longer covered in full by unit tests:" >&2; cat "$tmp/lost.txt" >&2; exit 1; }
echo "$(wc -l < "$list") listed functions are covered in full."
