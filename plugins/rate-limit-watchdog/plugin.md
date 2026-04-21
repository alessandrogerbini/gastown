+++
name = "rate-limit-watchdog"
description = "Probe the Anthropic API via gt anthropic broker and escalate on sustained 401/5xx"
version = 1

[gate]
type = "cooldown"
duration = "15m"

[tracking]
labels = ["plugin:rate-limit-watchdog", "category:observability"]
digest = true

[execution]
type = "script"
timeout = "30s"
notify_on_failure = false
+++

# Rate Limit Watchdog

Calls `gt anthropic probe --json` to confirm the town's active Anthropic
credential is healthy and surfaces rate-limit headroom. Escalates only
after three consecutive failures (anti-flap).

State is kept in `~/gt/.runtime/rate-limit-watchdog.state`.

Exit codes from `gt anthropic probe`:

- 0 — probe OK
- 2 — credential rejected (HTTP 401)
- 3 — no credential configured
- 4 — network / other error
