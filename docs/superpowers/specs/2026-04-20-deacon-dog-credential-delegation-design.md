# Deacon Dog Credential Delegation — Design Spec

**Bead:** gt-4hz
**Author:** gastown/crew/dave
**Date:** 2026-04-20
**Status:** Draft — pending mayor review

## Problem

Deacon dog plugins (e.g. the deleted `rate-limit-watchdog`) sometimes need to
call external services that require credentials — most importantly the Anthropic
API. Today, those plugins read `ANTHROPIC_API_KEY` out of the environment and
curl the API directly.

This breaks in two ways, both seen in production:

1. **Max-subscription towns have no API key.** The town authenticates Claude
   Code via OAuth (tokens stored in macOS Keychain or `~/.claude/.credentials.json`).
   There is no `ANTHROPIC_API_KEY` to pass through, so every plugin run fails
   its preflight and creates a P0 "plugin-run failed" bead. This is why
   `rate-limit-watchdog` was deleted in 6113a83 — it couldn't be reconciled
   with Max-only towns. Recurring watchdog escalations (hq-g2qn, hq-5o8g,
   hq-0cbt, hq-gugx, hq-b2d7, hq-x64i, hq-jhvz) all trace back to this.

2. **Raw credentials in plugin env are the wrong security model.** Even on
   API-key towns, `AgentEnv` (internal/config/env.go:354–416) forwards
   `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, AWS keys, and OAuth bearer
   tokens into every dog session. A plugin subprocess, any tool it shells to,
   and any helper it spawns inherits the raw secret for the full session
   lifetime. The mayor's stated preference is that credentials "flow through
   the system, not as raw keys in env vars" — mirroring the OAuth capability
   model used when the mayor spawns polecats.

## Goals

- Deacon dog plugins can make authenticated Anthropic API calls **without**
  reading `ANTHROPIC_API_KEY` from their env.
- Works identically on Max-OAuth towns and API-key towns; platform-agnostic
  (Linux, macOS, Windows).
- Plugins never see the raw credential. They invoke a gt subcommand that
  performs the call on their behalf.
- Pattern is extensible to other credentialed services (future: Bedrock,
  Vertex, custom proxy endpoints) without another redesign.
- Revive rate-limit-watchdog in a form that works on every town.
- Close the seven recurring watchdog escalation beads once the replacement
  is green for one cooldown cycle.

## Non-goals

- No new long-running broker daemon. All brokering happens in short-lived
  `gt` invocations.
- No capability-token exchange protocol (JWT/short-lived JWTs etc.). That
  level of decoupling is not warranted by the current threat model, which
  is "dog plugin is the same trust boundary as the mayor itself."
- Not migrating any working imperative Go dogs (Doctor, Reaper, Compactor,
  backups) — per docs/design/dog-execution-model.md, those stay as Go.
- Not reissuing or rotating OAuth tokens. That's quota/rotate.go's job.
- Not changing how polecats get credentials.

## Approaches considered

### A. Delegated broker subcommand (**chosen**)

Add `gt anthropic …` subcommands that resolve the active credential (Keychain
OAuth → `.credentials.json` OAuth → env API key, in that order) and perform
the HTTP call themselves. Plugins invoke the broker and receive a structured
JSON result. The raw token is never written to the plugin's env.

- Pros: small surface area, uses existing credential resolution
  (`ResolveAccountConfigDir` + `internal/quota/keychain.go`), platform
  parity via a thin `.credentials.json` reader, extensible to other
  providers.
- Cons: gt binary takes on Bearer-token HTTP responsibility (but it's
  already built on Go's stdlib `net/http` for telemetry and quota
  validation, so the blast radius is small).

### B. Delegated via Claude Code itself

Shell out from the plugin to `claude --print …` with the mayor's config
dir so Claude Code handles auth. Rejected: a rate-limit probe that costs a
full Claude turn (tokens + latency) defeats the purpose. Also couples every
probe to a specific Claude Code version.

### C. Env injection at dispatch

Deacon reads the OAuth token at dispatch time and injects it as
`ANTHROPIC_AUTH_TOKEN` into the dog's per-plugin env. Rejected: this is
precisely the anti-pattern the mayor called out. The raw token lives in
env for the plugin's duration and leaks to every subprocess.

### D. Capability-token broker with a long-running daemon

Full OAuth-style token exchange with a gt daemon speaking a local
protocol over a unix socket. Rejected as YAGNI — complexity is
disproportionate to the problem.

### E. No probing — infer rate-limit state from tmux session output

An earlier design discussion (hq-s2px handoff, 2026-04-10) explored
avoiding API probes entirely: scan Claude Code session output in tmux
panes for "rate limit" banners and surface them as signal. Rejected
for this spec because (1) the bead was re-dispatched with the explicit
title "OAuth credential delegation", indicating the mayor has since
chosen delegation over inference; (2) tmux scraping is fragile across
Claude Code versions and session states; (3) delegation solves the
credentialing problem for *any* plugin that needs API access, not just
rate-limit monitoring — making the broker reusable. The earlier option
remains viable as a follow-on if broker probing proves too costly; the
designs are not mutually exclusive.

## Chosen design

### Components

```
┌──────────────────────────────┐
│ Plugin run.sh (dog session)  │
│                              │
│   gt anthropic probe         │───── stdout JSON
└────────────┬─────────────────┘
             │ exec
             ▼
┌──────────────────────────────┐
│ internal/cmd/anthropic.go    │
│  (new, cobra subcommand)     │
└────────────┬─────────────────┘
             │
             ▼
┌──────────────────────────────┐
│ internal/anthropic/broker.go │
│  (new)                       │
│                              │
│  - ResolveCredential()       │
│  - HeadMessages() / Probe()  │
└──────┬───────────────┬───────┘
       │               │
       ▼               ▼
 keychain.go     .credentials.json
 (darwin OAuth)  (linux/windows
                  OAuth file reader,
                  new stub already
                  compatible)
                 fallback: env
                 ANTHROPIC_API_KEY /
                 ANTHROPIC_AUTH_TOKEN
```

### New package: `internal/anthropic`

One focused package. Exports:

```go
// Credential describes where a token came from and how to use it.
type Credential struct {
    Source CredentialSource // Keychain | CredsFile | EnvAPIKey | EnvAuthToken
    Token  string           // opaque bearer token or API key
    Header string           // either "x-api-key" (API key) or "Authorization: Bearer …"
}

// ResolveCredential returns the active Anthropic credential for the given
// townRoot, using the active account's CLAUDE_CONFIG_DIR on macOS/Linux,
// then falling back to process env. Never returns the raw token in errors.
func ResolveCredential(townRoot string) (*Credential, error)

// Probe performs a rate-limit-class, minimum-cost API call and returns the
// observable state (remaining tokens, rate-limit tier, http-status). It
// never echoes the raw credential.
func Probe(ctx context.Context, c *Credential) (*ProbeResult, error)
```

`Probe` uses a cheap request — a `HEAD /v1/messages` or the smallest possible
`/v1/messages?limit=1` call (whichever Anthropic supports best) and reads
only the `anthropic-ratelimit-*` response headers.

### New subcommand: `gt anthropic`

```
gt anthropic probe                 # JSON probe result (default for plugins)
gt anthropic whoami                # reports source + redacted credential id
gt anthropic rate-limit            # tabular human-readable version of probe
```

Flags on `gt anthropic probe`:
- `--json` (default): structured JSON output suitable for piping to `jq`.
- `--timeout <dur>`: HTTP timeout (default 10s).
- `--account <handle>`: probe a non-default account (debug use).

Exit codes:
- 0 — probe succeeded, API reachable and credential accepted.
- 2 — credential found but rejected (HTTP 401). Actionable: rotate or relogin.
- 3 — no credential available. Actionable: configure account or set env var.
- 4 — network / other error. Plugin should back off and retry.

### Credential source resolution order

1. **Active account's config dir** — resolved via
   `config.ResolveAccountConfigDir(constants.MayorAccountsPath(townRoot), "")`.
   Inside that dir:
   - macOS: read keychain service `Claude Code-credentials-<hash>` via
     existing `quota.KeychainServiceName` + `ReadKeychainToken`.
   - Linux/Windows: read `<configDir>/.credentials.json`. Verified format
     on the reference Linux town is:
     ```json
     {
       "claudeAiOauth": {
         "accessToken": "…",
         "expiresAt": 1745000000000,
         "refreshToken": "…",
         "rateLimitTier": "…",
         "subscriptionType": "…",
         "scopes": ["…"]
       }
     }
     ```
     Broker reads `claudeAiOauth.accessToken` as the bearer token.
     If `expiresAt` (Unix millis) is in the past, ignore and fall through.
     If the JSON parse fails, fall back to treating the whole file as an
     opaque bearer string (graceful degradation, matches
     `quota.ValidateKeychainToken`'s approach).
2. **Env**: `ANTHROPIC_AUTH_TOKEN` (OAuth bearer), then `ANTHROPIC_API_KEY`
   (x-api-key).
3. **None** — return a typed `ErrNoCredential` with guidance.

The resolution order mirrors what Claude Code itself does when starting up,
so `gt anthropic probe` sees the "same" credential that the running agents
would. This gives plugins a meaningful signal: if `probe` is healthy, agents
in this town are healthy too.

### Plugin contract change

Plugins that need API access invoke `gt anthropic probe` and parse its JSON.
They MUST NOT read `ANTHROPIC_API_KEY` directly. A documentation note in
`docs/design/plugin-credential-contract.md` and a linter check in
`internal/plugin/scanner.go` (warn, not error) catches regressions.

`AgentEnv` stops forwarding `ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN`
to dog sessions specifically (role="dog"). Other roles (polecat, mayor,
crew) are unchanged — they need the credential because the running agent
itself authenticates with it. Dogs don't run Claude turns inside the agent
for plugin work; they shell out to a bash script, so the only consumer that
needed the env was the plugin script, which we're replacing. This scope
change is the key isolation win.

### New plugin: `plugins/rate-limit-watchdog/`

Rewritten to use `gt anthropic probe` and removed from the fork-local
deletion. Works on Max towns and API-key towns uniformly. Cooldown gate
remains 15m. Escalates only when probe returns exit code 2 or 4 for three
consecutive runs (anti-flap).

### Data flow (before / after)

Before (rate-limit-watchdog as it existed):

```
daemon patrol → dog dispatch → dog session (env has ANTHROPIC_API_KEY
or doesn't) → bash run.sh → curl -H "x-api-key: $ANTHROPIC_API_KEY" … →
preflight fails on Max towns → P0 bead
```

After:

```
daemon patrol → dog dispatch → dog session (no Anthropic env var) →
bash run.sh → gt anthropic probe → internal/anthropic/broker →
(keychain|creds-file|env) → HTTP call → JSON to stdout →
plugin decides whether to escalate
```

### Error handling

- `gt anthropic probe` never prints the raw credential, even under `-v`.
  Log statements include only `source`, credential length, and expiry
  (where known).
- On 401, broker surfaces a clear hint (rotate / relogin / check account).
- On 5xx from the Anthropic API, broker returns exit 4 and suggests
  backoff — plugins implement the 3-consecutive-failure rule.
- Timeouts use `context.WithTimeout` at the broker layer; we don't rely
  on `net/http`'s default zero timeout.

### Testing

- **Unit tests** (`internal/anthropic/broker_test.go`): mock keychain,
  mock `.credentials.json` reader, httptest server for the probe HTTP
  call. Cover: each source precedence, expired keychain token, expired
  credentials.json, missing credential, 401, 200-with-headers,
  network-error, credential-never-logged assertion.
- **Platform tests**: build-tagged tests on darwin for keychain path
  (mirror `internal/quota/keychain_test.go` structure).
- **Integration test**: `internal/cmd/anthropic_test.go` spins up a fake
  Anthropic server and verifies the full cobra command path.
- **Plugin test**: `plugins/rate-limit-watchdog/run_test.sh` (new) runs
  with a stub `gt` on `PATH` that emits canned probe JSON and verifies
  escalation logic (flap protection).
- No test requires real Anthropic credentials.

### Telemetry

Emit an OTEL counter `gt.anthropic.probe` with attributes
`source=(keychain|creds-file|env-key|env-token|none)`, `outcome=(ok|401|5xx|network)`.
Nothing fancy — just enough to prove the migration doesn't silently
regress. Reuses the existing `GT_OTEL_METRICS_URL` path.

### Incremental / reversible

Every step is reversible up to the final cutover:

1. Land the `internal/anthropic` package + `gt anthropic probe` subcommand
   with no plugin changes. All existing plugins keep working.
2. Land the new `rate-limit-watchdog` plugin alongside nothing. Enable it
   opt-in via config flag. Run on dave's reference Linux town for a
   cooldown cycle, observe OTEL counters.
3. Drop `ANTHROPIC_API_KEY` / `ANTHROPIC_AUTH_TOKEN` from AgentEnv for
   role="dog" only. Other roles untouched.
4. Auto-close the seven recurring escalation beads with a note pointing
   at this spec and the new plugin.

If any step regresses, revert with a single commit.

## Open questions

- Does Anthropic's OAuth bearer flow work with `HEAD /v1/messages`, or do
  we need a different minimum-cost probe? To be verified during impl —
  may need `POST /v1/messages?stream=true` with max_tokens=1 and abort.
  Plan assumes `HEAD` works; if not, an equivalent 1-token probe is
  acceptable because it runs at most every 15 minutes per town.
- `.credentials.json` on Linux was verified to use
  `{claudeAiOauth: {accessToken, expiresAt(ms), refreshToken, rateLimitTier,
  subscriptionType, scopes}}`. Format stability isn't guaranteed by
  Anthropic, so the broker handles an opaque-string fallback (use the
  whole file as bearer token if JSON parse fails — same graceful-
  degradation pattern as `quota.ValidateKeychainToken`). Worth noting:
  `rateLimitTier` is literally what the watchdog wants to report; a
  future optimization could read it directly and skip the HTTP probe
  entirely. Out of scope for v1 — the HTTP probe is the stable contract.
- Windows credential storage: unknown. Falls back to env only on Windows
  for v1; file out a follow-up bead if Windows Max becomes a supported
  configuration.

## Acceptance criteria

- `gt anthropic probe` works on macOS (Keychain OAuth), Linux
  (credentials.json OAuth), and env-API-key configurations.
- A new `rate-limit-watchdog` plugin exists in `plugins/` and runs green
  on this reference town for one full cooldown cycle without creating
  spurious P0 beads.
- No plugin references `$ANTHROPIC_API_KEY` or `$ANTHROPIC_AUTH_TOKEN`
  in `run.sh`.
- `AgentEnv` for role="dog" no longer includes `ANTHROPIC_API_KEY` or
  `ANTHROPIC_AUTH_TOKEN`.
- All seven recurring watchdog escalation beads (hq-g2qn, hq-5o8g,
  hq-0cbt, hq-gugx, hq-b2d7, hq-x64i, hq-jhvz) are closed with a
  reference to this spec.
- New unit + integration tests pass in CI. No tests require live
  Anthropic credentials.
- Telemetry counter `gt.anthropic.probe` is visible in VictoriaMetrics
  when `GT_OTEL_METRICS_URL` is set.
