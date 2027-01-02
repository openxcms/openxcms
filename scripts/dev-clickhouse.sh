#!/usr/bin/env bash
# Starts and stops the development ClickHouse server and its loader (ADR
# 0045). They take memory and processor time all day, and every report works
# without them, from PostgreSQL. So start them only to work on ClickHouse.
#
#   scripts/dev-clickhouse.sh status
#   scripts/dev-clickhouse.sh start   # until stopped or the host restarts
#   scripts/dev-clickhouse.sh stop    # also no longer starts with the host
#
# The server is set up by hand (docs/clickhouse.md); its data stays when it stops.
set -euo pipefail
SERVER=openxcms-clickhouse.service
LOADER=openxcms-olap.service

has() { systemctl cat "$1" >/dev/null 2>&1; }
status() {
  for u in "$SERVER" "$LOADER"; do
    if has "$u"; then
      echo "$u: $(systemctl is-active "$u" || true), $(systemctl is-enabled "$u" || true)"
    else
      echo "$u: not installed"
    fi
  done
}

case "${1:-}" in
start)
  has "$SERVER" || { echo "$SERVER is not installed: see docs/clickhouse.md" >&2; exit 1; }
  has "$LOADER" || { echo "$LOADER is not installed: run scripts/install-dev-service.sh" >&2; exit 1; }
  systemctl start "$SERVER"
  systemctl start "$LOADER"
  status
  ;;
stop)
  for u in "$LOADER" "$SERVER"; do if has "$u"; then systemctl disable --now "$u"; fi; done
  status
  ;;
status) status ;;
*) sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2 ;;
esac
