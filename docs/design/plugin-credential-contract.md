# Plugin Credential Contract

Deacon dog plugin scripts (`plugins/<name>/run.sh`) MUST NOT read the
following environment variables directly:

- `ANTHROPIC_API_KEY`
- `ANTHROPIC_AUTH_TOKEN`

For dogs, `AgentEnv` (internal/config/env.go) deliberately strips these. Plugins
instead invoke the `gt anthropic` broker, which resolves the active
credential (Keychain → .credentials.json → env fallback) and never exposes
the raw token to the caller.

## Examples

### Old (do not do this)

```bash
curl -H "x-api-key: $ANTHROPIC_API_KEY" https://api.anthropic.com/v1/messages
```

### New

```bash
gt anthropic probe --json | jq '.rate_limit_headers'
```

See `docs/superpowers/specs/2026-04-20-deacon-dog-credential-delegation-design.md`
for the design rationale.
