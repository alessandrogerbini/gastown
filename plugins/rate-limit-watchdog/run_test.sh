#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

export GT_WATCHDOG_STATE="$TMP/state"
export GT_WATCHDOG_FLAP=3

# Fake gt + bd on PATH.
STUB_BIN="$TMP/bin"
mkdir -p "$STUB_BIN"
export PATH="$STUB_BIN:$PATH"

make_stub() {
  local name="$1" exit_code="$2" output="$3"
  cat > "$STUB_BIN/$name" <<EOF
#!/usr/bin/env bash
echo "$output"
exit $exit_code
EOF
  chmod +x "$STUB_BIN/$name"
}

make_stub bd 0 "bd-ok"
make_stub gt 0 '{"http_status":200,"source":"creds-file"}'

run_case() {
  local label="$1" expected_state="$2"
  bash "$SCRIPT_DIR/run.sh" >/dev/null 2>&1
  local got
  got=$(cat "$GT_WATCHDOG_STATE")
  if [[ "$got" != "$expected_state" ]]; then
    echo "FAIL: $label — state=$got want=$expected_state" >&2
    exit 1
  fi
}

run_case "probe-ok-resets-state" 0

make_stub gt 4 '{"http_status":500}'
run_case "first-failure" 1
run_case "second-failure" 2
run_case "third-failure-triggers-escalate" 3

make_stub gt 0 '{"http_status":200}'
run_case "recovery-resets" 0

echo "run_test.sh: all cases passed"
