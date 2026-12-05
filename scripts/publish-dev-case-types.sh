#!/usr/bin/env bash
# Publishes the fictional example case types to the development court
# (EXAMPLE-PROBATE) through the API, as the development configuration
# manager (Daniel Whitfield, migrations/dev-seed/0006_court.sql): each is a
# caseType.publish command on the write path, never a direct database write.
# A version already published is reported and left as it is.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ "${OPENXCMS_ENV:-}" == DEV ]] || { echo "development only: set OPENXCMS_ENV=DEV" >&2; exit 1; }
API="${API:-http://127.0.0.1:8095/workspace/api/v1}"
MANAGER=c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22
COURT=EXAMPLE-PROBATE
for _ in $(seq 30); do curl -fsS -o /dev/null -b "natcms_dev_user=$MANAGER" "$API/queues" 2>/dev/null && break; sleep 1; done
for def in definitions/examples/*.yaml; do
  [[ "$def" == *.scenario.yaml ]] && continue
  json="$(go run ./cmd/defsim -json "$def")"
  code="$(jq -r .caseType.code <<<"$json")"
  # The same definition always has the same request ID, so a rerun recovers
  # the first publication's outcome instead of publishing again.
  req="publish-$(sha256sum <<<"$json" | cut -c1-32)"
  body="$(jq -nc --arg req "$req" --arg court "$COURT" --arg code "$code" --argjson def "$json" \
    '{type: "caseType.publish", requestId: $req, target: {court: $court, caseType: $code}, input: {definition: $def}}')"
  id="$(curl -fsS -b "natcms_dev_user=$MANAGER" -H 'Content-Type: application/json' --data-binary "$body" "$API/commands" | jq -r .commandId)"
  for _ in $(seq 30); do
    out="$(curl -sS -b "natcms_dev_user=$MANAGER" "$API/commands/$id")"
    [[ "$(jq -r '.outcome // empty' <<<"$out")" != "" ]] && break
    sleep 1
  done
  echo "$def: $(jq -r '[.outcome, .reason] | map(select(. != null)) | join(": ")' <<<"$out")"
done
