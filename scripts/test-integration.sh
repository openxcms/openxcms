#!/usr/bin/env bash
# Runs the integration tests in two halves at once. Most of their time goes
# to waiting for the databases, so this is quicker even on two processors.
#
#   source <(scripts/dev-db.sh env)
#   OPENXCMS_ENV=DEV scripts/test-integration.sh        # the log of a half that fails
#   OPENXCMS_ENV=DEV scripts/test-integration.sh -v     # both logs in full
#
# The halves are balanced by how long each test took the last time
# (~/.cache/openxcms/integration-times). Each half has schemas and partition
# locks of its own. Two browsers and two sets of connections need more
# memory: on a small machine, run `go test ./tests/integration` instead.
set -euo pipefail
cd "$(dirname "$0")/.."
[ "${OPENXCMS_ENV:-}" = DEV ] || { echo "Set OPENXCMS_ENV=DEV to run the tests." >&2; exit 1; }
timeout=${OPENXCMS_TEST_TIMEOUT:-20m}
times=${XDG_CACHE_HOME:-$HOME/.cache}/openxcms/integration-times
mkdir -p "$(dirname "$times")"
touch "$times"
tmp=$(mktemp -d)
finished=no
pids=()
# Stopped early, it ends the tests it started and keeps their logs.
trap 'if [ $finished = yes ]; then rm -rf "$tmp"; else [ ${#pids[@]} = 0 ] || kill "${pids[@]}" 2>/dev/null || true; echo "stopped; the logs so far are in $tmp" >&2; fi' EXIT
trap 'exit 130' INT TERM HUP

go test -c -o "$tmp/tests" ./tests/integration
cd tests/integration # where go test runs them
"$tmp/tests" -test.list '^Test' | grep '^Test' > "$tmp/names"
# The longest first, each to the half with less to do. A new test counts as 2 s.
awk 'FILENAME == ARGV[1] { took[$1] = $2; next } { print ($1 in took ? took[$1] : 2), $1 }' "$times" "$tmp/names" | sort -rn |
  awk -v dir="$tmp" '{ h = a <= b ? 1 : 2; if (h == 1) a += $1; else b += $1; print $2 > (dir "/half" h) }'

for h in 1 2; do
  [ -s "$tmp/half$h" ] || continue
  "$tmp/tests" -test.v -test.timeout "$timeout" -test.run "^($(paste -sd'|' "$tmp/half$h"))\$" > "$tmp/log$h" 2>&1 &
  pids+=($!)
done
failed=0
for i in "${!pids[@]}"; do
  ok=yes
  wait "${pids[$i]}" || { ok=no; failed=1; }
  log=$tmp/log$((i + 1))
  if [ "${1:-}" = -v ]; then
    cat "$log"
  elif [ $ok = no ]; then
    grep -vE '^(=== |--- PASS|    --- PASS)' "$log" || true
  fi
  echo "half $((i + 1)): $(wc -l < "$tmp/half$((i + 1))") tests, passed: $ok"
done
# No test may be lost between the halves.
ran=$(cat "$tmp"/log? | grep -cE '^--- (PASS|FAIL|SKIP)' || true)
if [ "$failed" = 0 ] && [ "$ran" != "$(wc -l < "$tmp/names")" ]; then
  echo "only $ran of $(wc -l < "$tmp/names") tests ran" >&2
  failed=1
fi
if [ "$failed" = 0 ]; then
  cat "$tmp"/log? | sed -nE 's/^--- PASS: ([^ ]+) \(([0-9.]+)s\)$/\1 \2/p' > "$times"
fi
finished=yes
exit "$failed"
