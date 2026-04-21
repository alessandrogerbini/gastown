#!/usr/bin/env bash
set -euo pipefail

STATE_FILE="${GT_WATCHDOG_STATE:-$HOME/gt/.runtime/rate-limit-watchdog.state}"
FLAP_THRESHOLD="${GT_WATCHDOG_FLAP:-3}"

mkdir -p "$(dirname "$STATE_FILE")"

PREV=0
if [[ -f "$STATE_FILE" ]]; then
  PREV=$(cat "$STATE_FILE" 2>/dev/null || echo 0)
fi

set +e
PROBE_OUTPUT=$(gt anthropic probe --json 2>&1)
PROBE_CODE=$?
set -e

case "$PROBE_CODE" in
  0)
    echo "$PROBE_OUTPUT"
    echo 0 > "$STATE_FILE"
    bd create "rate-limit-watchdog: ok" -t chore --ephemeral \
      -l type:plugin-run,plugin:rate-limit-watchdog,result:success \
      -d "probe ok" --silent 2>/dev/null || true
    exit 0
    ;;
  3)
    echo "rate-limit-watchdog: no credential — nothing to probe" >&2
    echo 0 > "$STATE_FILE"
    bd create "rate-limit-watchdog: no-credential" -t chore --ephemeral \
      -l type:plugin-run,plugin:rate-limit-watchdog,result:skipped \
      -d "no credential configured" --silent 2>/dev/null || true
    exit 0
    ;;
  2|4)
    NEXT=$((PREV + 1))
    echo "$NEXT" > "$STATE_FILE"
    if [[ "$NEXT" -ge "$FLAP_THRESHOLD" ]]; then
      gt escalate "rate-limit-watchdog: ${NEXT} consecutive probe failures (exit $PROBE_CODE)" \
        --severity medium \
        --reason "gt anthropic probe has failed ${NEXT} times in a row (exit $PROBE_CODE). Last output: ${PROBE_OUTPUT}" \
        2>/dev/null || true
      bd create "rate-limit-watchdog: escalated (${NEXT} consecutive failures)" -t chore --ephemeral \
        -l type:plugin-run,plugin:rate-limit-watchdog,result:warning \
        -d "escalated after ${NEXT} consecutive failures" --silent 2>/dev/null || true
    else
      bd create "rate-limit-watchdog: transient failure (${NEXT}/${FLAP_THRESHOLD})" -t chore --ephemeral \
        -l type:plugin-run,plugin:rate-limit-watchdog,result:warning \
        -d "${NEXT}/${FLAP_THRESHOLD} consecutive failures" --silent 2>/dev/null || true
    fi
    exit 0
    ;;
  *)
    echo "rate-limit-watchdog: unexpected exit $PROBE_CODE" >&2
    exit 0
    ;;
esac
