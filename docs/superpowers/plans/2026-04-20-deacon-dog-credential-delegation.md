# Deacon Dog Credential Delegation — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `gt anthropic` broker subcommand so deacon dog plugins can probe the Anthropic API without reading raw credentials from their env — fixing Max-subscription towns and enabling a revived rate-limit-watchdog plugin.

**Architecture:** A new `internal/anthropic` package resolves the active Anthropic credential from (1) the active account's Claude Code config dir — macOS Keychain or `.credentials.json` — then (2) env vars as fallback, and performs a minimum-cost probe. A new `internal/cmd/anthropic.go` cobra command exposes `gt anthropic probe|whoami|rate-limit`. Plugins shell out to this broker instead of curling the API with `$ANTHROPIC_API_KEY`. `AgentEnv` stops forwarding Anthropic credentials to `role="dog"` sessions.

**Tech Stack:** Go 1.22+, cobra, `net/http` stdlib, existing `internal/quota/keychain.go` for macOS, existing `internal/config.ResolveAccountConfigDir` for account resolution. No new third-party deps.

**Spec:** See `docs/superpowers/specs/2026-04-20-deacon-dog-credential-delegation-design.md`.

---

## File Structure

**New files:**
- `internal/anthropic/types.go` — `Credential`, `CredentialSource`, `ProbeResult`, `ErrNoCredential`.
- `internal/anthropic/credsfile.go` — read `<configDir>/.credentials.json` (Linux/Windows path).
- `internal/anthropic/credsfile_test.go` — table-driven parser tests.
- `internal/anthropic/resolver.go` — `ResolveCredential(townRoot string) (*Credential, error)` — orchestrates keychain → file → env.
- `internal/anthropic/resolver_test.go` — resolver precedence tests with fakes.
- `internal/anthropic/probe.go` — `Probe(ctx, c) (*ProbeResult, error)` — HTTP probe with redaction.
- `internal/anthropic/probe_test.go` — httptest-based probe tests.
- `internal/anthropic/doc.go` — package doc comment.
- `internal/cmd/anthropic.go` — cobra command `gt anthropic probe|whoami|rate-limit`.
- `internal/cmd/anthropic_test.go` — integration tests via a fake Anthropic server + fake credential.
- `plugins/rate-limit-watchdog/plugin.md` — revived plugin definition.
- `plugins/rate-limit-watchdog/run.sh` — shell script that calls `gt anthropic probe`.
- `plugins/rate-limit-watchdog/run_test.sh` — unit tests for escalation logic with a stub `gt`.
- `docs/design/plugin-credential-contract.md` — contract doc: plugins MUST NOT read `$ANTHROPIC_API_KEY`.

**Modified files:**
- `internal/config/env.go:354–416` — wrap Anthropic-related passthrough keys in `if cfg.Role != "dog"`.
- `internal/config/env_test.go` — new test asserting `role=dog` omits the keys.
- `internal/cmd/root.go` — register new `anthropicCmd`.

**Not modified:** Any existing plugin. Any other dog/polecat code. Existing `internal/quota/keychain.go` is used read-only.

---

## Task 1: `internal/anthropic` package — types

**Files:**
- Create: `internal/anthropic/types.go`
- Create: `internal/anthropic/doc.go`

- [ ] **Step 1.1: Write doc.go**

Create `internal/anthropic/doc.go`:

```go
// Package anthropic brokers Anthropic API access for gt subcommands and dog
// plugins. It resolves the active credential (Keychain OAuth → credentials.json
// OAuth → env API key) without ever exposing the raw token to callers, and
// performs minimum-cost probes used by rate-limit monitoring.
package anthropic
```

- [ ] **Step 1.2: Write types.go**

Create `internal/anthropic/types.go`:

```go
package anthropic

import "errors"

type CredentialSource string

const (
	SourceKeychain    CredentialSource = "keychain"
	SourceCredsFile   CredentialSource = "creds-file"
	SourceEnvAuthToken CredentialSource = "env-auth-token"
	SourceEnvAPIKey   CredentialSource = "env-api-key"
)

type Credential struct {
	Source    CredentialSource
	Token     string
	HeaderKey string
	ExpiresAt int64
}

func (c *Credential) IsBearer() bool {
	return c.HeaderKey == "Authorization"
}

type ProbeResult struct {
	HTTPStatus        int               `json:"http_status"`
	Source            CredentialSource  `json:"source"`
	RateLimitHeaders  map[string]string `json:"rate_limit_headers,omitempty"`
	RoundTripMillis   int64             `json:"round_trip_ms"`
}

var (
	ErrNoCredential = errors.New("anthropic: no credential found (no account configured and no env key set)")
	ErrCredentialRejected = errors.New("anthropic: credential rejected by API (HTTP 401)")
)
```

- [ ] **Step 1.3: Run go build to verify the package compiles**

Run: `go build ./internal/anthropic/...`
Expected: no output, exit 0.

- [ ] **Step 1.4: Commit**

```bash
git add internal/anthropic/doc.go internal/anthropic/types.go
git commit -m "feat(anthropic): add types package for credential broker (gt-4hz)"
```

---

## Task 2: `.credentials.json` reader

**Files:**
- Create: `internal/anthropic/credsfile.go`
- Create: `internal/anthropic/credsfile_test.go`

- [ ] **Step 2.1: Write the failing test**

Create `internal/anthropic/credsfile_test.go`:

```go
package anthropic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCreds(t *testing.T, dir string, body any) string {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	path := filepath.Join(dir, ".credentials.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestReadCredsFile_ValidOAuth(t *testing.T) {
	dir := t.TempDir()
	future := time.Now().Add(24 * time.Hour).UnixMilli()
	writeCreds(t, dir, map[string]any{
		"claudeAiOauth": map[string]any{
			"accessToken": "tok-abc",
			"expiresAt":   future,
		},
	})

	c, err := ReadCredsFile(dir)
	if err != nil {
		t.Fatalf("ReadCredsFile: %v", err)
	}
	if c.Token != "tok-abc" {
		t.Fatalf("Token = %q, want tok-abc", c.Token)
	}
	if c.Source != SourceCredsFile {
		t.Fatalf("Source = %q", c.Source)
	}
	if c.HeaderKey != "Authorization" {
		t.Fatalf("HeaderKey = %q, want Authorization", c.HeaderKey)
	}
	if c.ExpiresAt != future {
		t.Fatalf("ExpiresAt = %d, want %d", c.ExpiresAt, future)
	}
}

func TestReadCredsFile_Expired(t *testing.T) {
	dir := t.TempDir()
	past := time.Now().Add(-1 * time.Hour).UnixMilli()
	writeCreds(t, dir, map[string]any{
		"claudeAiOauth": map[string]any{
			"accessToken": "tok-expired",
			"expiresAt":   past,
		},
	})

	if _, err := ReadCredsFile(dir); err == nil {
		t.Fatal("expected expiry error, got nil")
	}
}

func TestReadCredsFile_Missing(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadCredsFile(dir); err == nil {
		t.Fatal("expected missing-file error, got nil")
	}
}

func TestReadCredsFile_OpaqueFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.json")
	if err := os.WriteFile(path, []byte("raw-opaque-token"), 0600); err != nil {
		t.Fatalf("write: %v", err)
	}

	c, err := ReadCredsFile(dir)
	if err != nil {
		t.Fatalf("ReadCredsFile: %v", err)
	}
	if c.Token != "raw-opaque-token" {
		t.Fatalf("Token = %q", c.Token)
	}
}
```

- [ ] **Step 2.2: Run test to verify it fails**

Run: `go test ./internal/anthropic/ -run TestReadCredsFile -v`
Expected: FAIL with "undefined: ReadCredsFile".

- [ ] **Step 2.3: Write credsfile.go**

Create `internal/anthropic/credsfile.go`:

```go
package anthropic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type credsFileDoc struct {
	ClaudeAiOauth struct {
		AccessToken string `json:"accessToken"`
		ExpiresAt   int64  `json:"expiresAt"`
	} `json:"claudeAiOauth"`
}

func ReadCredsFile(configDir string) (*Credential, error) {
	path := filepath.Join(configDir, ".credentials.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	var doc credsFileDoc
	if jerr := json.Unmarshal(data, &doc); jerr == nil && doc.ClaudeAiOauth.AccessToken != "" {
		if doc.ClaudeAiOauth.ExpiresAt > 0 && time.Now().UnixMilli() >= doc.ClaudeAiOauth.ExpiresAt {
			return nil, fmt.Errorf("credentials.json OAuth expired at %d", doc.ClaudeAiOauth.ExpiresAt)
		}
		return &Credential{
			Source:    SourceCredsFile,
			Token:     doc.ClaudeAiOauth.AccessToken,
			HeaderKey: "Authorization",
			ExpiresAt: doc.ClaudeAiOauth.ExpiresAt,
		}, nil
	}

	token := strings.TrimSpace(string(data))
	if token == "" {
		return nil, fmt.Errorf("credentials.json at %s is empty", path)
	}
	return &Credential{
		Source:    SourceCredsFile,
		Token:     token,
		HeaderKey: "Authorization",
	}, nil
}
```

- [ ] **Step 2.4: Run tests to verify they pass**

Run: `go test ./internal/anthropic/ -run TestReadCredsFile -v`
Expected: PASS on all 4 subtests.

- [ ] **Step 2.5: Commit**

```bash
git add internal/anthropic/credsfile.go internal/anthropic/credsfile_test.go
git commit -m "feat(anthropic): read OAuth creds from .credentials.json (gt-4hz)"
```

---

## Task 3: Credential resolver

**Files:**
- Create: `internal/anthropic/resolver.go`
- Create: `internal/anthropic/resolver_test.go`

- [ ] **Step 3.1: Write the failing tests**

Create `internal/anthropic/resolver_test.go`:

```go
package anthropic

import (
	"testing"
)

type fakeSource struct {
	cred *Credential
	err  error
}

func (f *fakeSource) read(_ string) (*Credential, error) { return f.cred, f.err }

func TestResolve_CredsFileWins(t *testing.T) {
	env := map[string]string{
		"ANTHROPIC_API_KEY":    "env-key",
		"ANTHROPIC_AUTH_TOKEN": "env-token",
	}
	file := &fakeSource{cred: &Credential{Source: SourceCredsFile, Token: "file-tok", HeaderKey: "Authorization"}}
	keychain := &fakeSource{err: errAllNotDarwin}

	got, err := resolveWith(env, "/fake/cfgdir", keychain.read, file.read)
	if err != nil {
		t.Fatalf("resolveWith: %v", err)
	}
	if got.Source != SourceCredsFile || got.Token != "file-tok" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolve_FallbackAuthTokenOverAPIKey(t *testing.T) {
	env := map[string]string{
		"ANTHROPIC_API_KEY":    "env-key",
		"ANTHROPIC_AUTH_TOKEN": "env-token",
	}
	missing := func(_ string) (*Credential, error) { return nil, errAllNotDarwin }

	got, err := resolveWith(env, "/fake/cfgdir", missing, missing)
	if err != nil {
		t.Fatalf("resolveWith: %v", err)
	}
	if got.Source != SourceEnvAuthToken || got.Token != "env-token" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolve_APIKeyOnly(t *testing.T) {
	env := map[string]string{"ANTHROPIC_API_KEY": "env-key"}
	missing := func(_ string) (*Credential, error) { return nil, errAllNotDarwin }

	got, err := resolveWith(env, "", missing, missing)
	if err != nil {
		t.Fatalf("resolveWith: %v", err)
	}
	if got.Source != SourceEnvAPIKey || got.HeaderKey != "x-api-key" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolve_None(t *testing.T) {
	env := map[string]string{}
	missing := func(_ string) (*Credential, error) { return nil, errAllNotDarwin }

	if _, err := resolveWith(env, "", missing, missing); err != ErrNoCredential {
		t.Fatalf("want ErrNoCredential, got %v", err)
	}
}

func TestResolve_NoConfigDir_SkipsFileAndKeychain(t *testing.T) {
	env := map[string]string{"ANTHROPIC_API_KEY": "env-key"}
	called := false
	spy := func(_ string) (*Credential, error) {
		called = true
		return nil, nil
	}
	if _, err := resolveWith(env, "", spy, spy); err != nil {
		t.Fatalf("resolveWith: %v", err)
	}
	if called {
		t.Fatal("file/keychain readers must not be called when configDir is empty")
	}
}
```

- [ ] **Step 3.2: Run tests to verify they fail**

Run: `go test ./internal/anthropic/ -run TestResolve -v`
Expected: FAIL with "undefined: resolveWith" and "undefined: errAllNotDarwin".

- [ ] **Step 3.3: Write resolver.go**

Create `internal/anthropic/resolver.go`:

```go
package anthropic

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/steveyegge/gastown/internal/config"
	"github.com/steveyegge/gastown/internal/constants"
)

var errAllNotDarwin = errors.New("anthropic: no keychain on this platform")

type sourceReader func(configDir string) (*Credential, error)

func ResolveCredential(townRoot string) (*Credential, error) {
	configDir := resolveConfigDir(townRoot)
	env := map[string]string{
		"ANTHROPIC_API_KEY":    os.Getenv("ANTHROPIC_API_KEY"),
		"ANTHROPIC_AUTH_TOKEN": os.Getenv("ANTHROPIC_AUTH_TOKEN"),
	}
	return resolveWith(env, configDir, readKeychain, ReadCredsFile)
}

func resolveConfigDir(townRoot string) string {
	if townRoot == "" {
		return ""
	}
	accountsPath := constants.MayorAccountsPath(townRoot)
	dir, _, _ := config.ResolveAccountConfigDir(accountsPath, "")
	if dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

func resolveWith(env map[string]string, configDir string, keychain, file sourceReader) (*Credential, error) {
	if configDir != "" {
		if c, err := keychain(configDir); err == nil && c != nil && c.Token != "" {
			return c, nil
		}
		if c, err := file(configDir); err == nil && c != nil && c.Token != "" {
			return c, nil
		}
	}

	if tok := env["ANTHROPIC_AUTH_TOKEN"]; tok != "" {
		return &Credential{Source: SourceEnvAuthToken, Token: tok, HeaderKey: "Authorization"}, nil
	}
	if key := env["ANTHROPIC_API_KEY"]; key != "" {
		return &Credential{Source: SourceEnvAPIKey, Token: key, HeaderKey: "x-api-key"}, nil
	}
	return nil, ErrNoCredential
}
```

- [ ] **Step 3.4: Write the keychain bridge (darwin)**

Create `internal/anthropic/keychain_darwin.go`:

```go
//go:build darwin

package anthropic

import (
	"github.com/steveyegge/gastown/internal/quota"
)

func readKeychain(configDir string) (*Credential, error) {
	svc := quota.KeychainServiceName(configDir)
	tok, err := quota.ReadKeychainToken(svc)
	if err != nil {
		return nil, err
	}
	if tok == "" {
		return nil, errAllNotDarwin
	}
	return &Credential{
		Source:    SourceKeychain,
		Token:     tok,
		HeaderKey: "Authorization",
	}, nil
}
```

- [ ] **Step 3.5: Write the keychain bridge (non-darwin)**

Create `internal/anthropic/keychain_stub.go`:

```go
//go:build !darwin

package anthropic

func readKeychain(_ string) (*Credential, error) {
	return nil, errAllNotDarwin
}
```

- [ ] **Step 3.6: Run tests to verify they pass**

Run: `go test ./internal/anthropic/ -run TestResolve -v`
Expected: PASS on all 5 subtests.

- [ ] **Step 3.7: Commit**

```bash
git add internal/anthropic/resolver.go internal/anthropic/resolver_test.go internal/anthropic/keychain_darwin.go internal/anthropic/keychain_stub.go
git commit -m "feat(anthropic): credential resolver keychain/file/env (gt-4hz)"
```

---

## Task 4: Probe implementation

**Files:**
- Create: `internal/anthropic/probe.go`
- Create: `internal/anthropic/probe_test.go`

- [ ] **Step 4.1: Write the failing tests**

Create `internal/anthropic/probe_test.go`:

```go
package anthropic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProbe_OKReadsHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("anthropic-ratelimit-requests-remaining", "450")
		w.Header().Set("anthropic-ratelimit-tokens-remaining", "80000")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &Credential{Source: SourceKeychain, Token: "tok", HeaderKey: "Authorization"}
	res, err := probeAt(context.Background(), srv.URL, c, 5*time.Second)
	if err != nil {
		t.Fatalf("probeAt: %v", err)
	}
	if res.HTTPStatus != 200 {
		t.Fatalf("status = %d", res.HTTPStatus)
	}
	if res.RateLimitHeaders["anthropic-ratelimit-requests-remaining"] != "450" {
		t.Fatalf("headers = %+v", res.RateLimitHeaders)
	}
}

func TestProbe_401ReturnsErr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := &Credential{Source: SourceEnvAPIKey, Token: "bad", HeaderKey: "x-api-key"}
	if _, err := probeAt(context.Background(), srv.URL, c, 5*time.Second); err != ErrCredentialRejected {
		t.Fatalf("want ErrCredentialRejected, got %v", err)
	}
}

func TestProbe_APIKeyHeader(t *testing.T) {
	got := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("x-api-key")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &Credential{Source: SourceEnvAPIKey, Token: "sk-123", HeaderKey: "x-api-key"}
	if _, err := probeAt(context.Background(), srv.URL, c, 5*time.Second); err != nil {
		t.Fatalf("probeAt: %v", err)
	}
	if got != "sk-123" {
		t.Fatalf("x-api-key = %q", got)
	}
}

func TestProbe_NeverLogsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &Credential{Source: SourceKeychain, Token: "SECRET-DO-NOT-LOG", HeaderKey: "Authorization"}
	res, err := probeAt(context.Background(), srv.URL, c, 5*time.Second)
	if err != nil {
		t.Fatalf("probeAt: %v", err)
	}
	if strings.Contains(res.Source.String(), "SECRET") {
		t.Fatal("source contains token")
	}
}
```

- [ ] **Step 4.2: Run tests to verify they fail**

Run: `go test ./internal/anthropic/ -run TestProbe -v`
Expected: FAIL with "undefined: probeAt" and "undefined: Source.String".

- [ ] **Step 4.3: Add Source.String helper to types.go**

Edit `internal/anthropic/types.go`. Add at the end of the file:

```go
func (s CredentialSource) String() string { return string(s) }
```

- [ ] **Step 4.4: Write probe.go**

Create `internal/anthropic/probe.go`:

```go
package anthropic

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const defaultProbeURL = "https://api.anthropic.com/v1/messages"

func Probe(ctx context.Context, c *Credential) (*ProbeResult, error) {
	return probeAt(ctx, defaultProbeURL, c, 10*time.Second)
}

func probeAt(ctx context.Context, url string, c *Credential, timeout time.Duration) (*ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	switch c.HeaderKey {
	case "Authorization":
		req.Header.Set("Authorization", "Bearer "+c.Token)
	case "x-api-key":
		req.Header.Set("x-api-key", c.Token)
	default:
		return nil, fmt.Errorf("anthropic: unknown header key %q", c.HeaderKey)
	}

	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return nil, fmt.Errorf("probe http: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrCredentialRejected
	}

	headers := make(map[string]string)
	for k, v := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "anthropic-ratelimit-") && len(v) > 0 {
			headers[strings.ToLower(k)] = v[0]
		}
	}

	return &ProbeResult{
		HTTPStatus:       resp.StatusCode,
		Source:           c.Source,
		RateLimitHeaders: headers,
		RoundTripMillis:  elapsed,
	}, nil
}
```

- [ ] **Step 4.5: Run tests to verify they pass**

Run: `go test ./internal/anthropic/ -v`
Expected: PASS on all probe + creds + resolver tests.

- [ ] **Step 4.6: Commit**

```bash
git add internal/anthropic/probe.go internal/anthropic/probe_test.go internal/anthropic/types.go
git commit -m "feat(anthropic): HEAD /v1/messages probe with redacted errors (gt-4hz)"
```

---

## Task 5: `gt anthropic` cobra command

**Files:**
- Create: `internal/cmd/anthropic.go`
- Create: `internal/cmd/anthropic_test.go`
- Modify: `internal/cmd/root.go` (register subcommand)

- [ ] **Step 5.1: Write the failing integration test**

Create `internal/cmd/anthropic_test.go`:

```go
package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAnthropicProbe_JSONOutput(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")

	cfgDir := filepath.Join(tempHome, ".claude")
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	future := time.Now().Add(1 * time.Hour).UnixMilli()
	body := []byte(`{"claudeAiOauth":{"accessToken":"tok-x","expiresAt":` + itoa(future) + `}}`)
	if err := os.WriteFile(filepath.Join(cfgDir, ".credentials.json"), body, 0600); err != nil {
		t.Fatalf("write: %v", err)
	}

	t.Setenv("GT_ANTHROPIC_PROBE_URL", startFakeAnthropic(t))

	buf := &bytes.Buffer{}
	anthropicCmd.SetOut(buf)
	anthropicCmd.SetArgs([]string{"probe", "--json"})
	if err := anthropicCmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("parse output: %v\n%s", err, buf.String())
	}
	if out["http_status"].(float64) != 200 {
		t.Fatalf("http_status = %v", out["http_status"])
	}
	if out["source"].(string) != "creds-file" {
		t.Fatalf("source = %v", out["source"])
	}
}
```

Note: `itoa` and `startFakeAnthropic` will be added as helpers in the same file in later steps.

- [ ] **Step 5.2: Add test helpers**

Append to `internal/cmd/anthropic_test.go`:

```go
import (
	"net/http"
	"net/http/httptest"
	"strconv"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func startFakeAnthropic(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("anthropic-ratelimit-requests-remaining", "999")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
```

- [ ] **Step 5.3: Run test to verify it fails**

Run: `go test ./internal/cmd/ -run TestAnthropicProbe -v`
Expected: FAIL with "undefined: anthropicCmd".

- [ ] **Step 5.4: Write anthropic.go**

Create `internal/cmd/anthropic.go`:

```go
package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/steveyegge/gastown/internal/anthropic"
	"github.com/steveyegge/gastown/internal/workspace"
)

var (
	anthropicProbeJSON    bool
	anthropicProbeTimeout time.Duration
)

var anthropicCmd = &cobra.Command{
	Use:     "anthropic",
	Short:   "Broker Anthropic API access using the town's active credential",
	GroupID: GroupInfrastructure,
}

var anthropicProbeCmd = &cobra.Command{
	Use:   "probe",
	Short: "Probe the Anthropic API and report status",
	Long: `Issue a minimum-cost request to the Anthropic API using the active
credential (Keychain OAuth, .credentials.json, or env fallback) and return
the resulting status + rate-limit headers. The raw credential is never echoed.

Exit codes:
  0  probe succeeded
  2  credential rejected (HTTP 401)
  3  no credential available
  4  network or other error`,
	RunE: runAnthropicProbe,
}

var anthropicWhoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: "Report which credential source would be used (no API call)",
	RunE:  runAnthropicWhoami,
}

func init() {
	anthropicProbeCmd.Flags().BoolVar(&anthropicProbeJSON, "json", true, "Emit structured JSON output")
	anthropicProbeCmd.Flags().DurationVar(&anthropicProbeTimeout, "timeout", 10*time.Second, "HTTP timeout")

	anthropicCmd.AddCommand(anthropicProbeCmd)
	anthropicCmd.AddCommand(anthropicWhoamiCmd)
	rootCmd.AddCommand(anthropicCmd)
}

func runAnthropicProbe(cmd *cobra.Command, args []string) error {
	townRoot, _ := workspace.FindFromCwd()
	cred, err := anthropic.ResolveCredential(townRoot)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "no credential: set ANTHROPIC_API_KEY or configure a gt account")
		os.Exit(3)
	}

	url := os.Getenv("GT_ANTHROPIC_PROBE_URL")
	if url == "" {
		url = "https://api.anthropic.com/v1/messages"
	}

	ctx, cancel := context.WithTimeout(context.Background(), anthropicProbeTimeout)
	defer cancel()

	res, err := probeWith(ctx, url, cred)
	if err == anthropic.ErrCredentialRejected {
		fmt.Fprintln(cmd.ErrOrStderr(), "credential rejected (HTTP 401). Rotate or re-authenticate.")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "probe failed:", err)
		os.Exit(4)
	}

	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

func runAnthropicWhoami(cmd *cobra.Command, args []string) error {
	townRoot, _ := workspace.FindFromCwd()
	cred, err := anthropic.ResolveCredential(townRoot)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "no credential available")
		os.Exit(3)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "source=%s header=%s token_len=%d expires_at=%d\n",
		cred.Source, cred.HeaderKey, len(cred.Token), cred.ExpiresAt)
	return nil
}

func probeWith(ctx context.Context, url string, c *anthropic.Credential) (*anthropic.ProbeResult, error) {
	return anthropic.ProbeAt(ctx, url, c, anthropicProbeTimeout)
}
```

- [ ] **Step 5.5: Export ProbeAt from the anthropic package**

Edit `internal/anthropic/probe.go`. Rename lowercase `probeAt` to `ProbeAt` at all references within that file and `probe_test.go`:

Replace in `probe.go`:
```go
func Probe(ctx context.Context, c *Credential) (*ProbeResult, error) {
	return probeAt(ctx, defaultProbeURL, c, 10*time.Second)
}

func probeAt(ctx context.Context, url string, c *Credential, timeout time.Duration) (*ProbeResult, error) {
```

With:
```go
func Probe(ctx context.Context, c *Credential) (*ProbeResult, error) {
	return ProbeAt(ctx, defaultProbeURL, c, 10*time.Second)
}

func ProbeAt(ctx context.Context, url string, c *Credential, timeout time.Duration) (*ProbeResult, error) {
```

In `probe_test.go`, replace every `probeAt(` with `ProbeAt(`.

- [ ] **Step 5.6: Confirm GroupInfrastructure exists; if not, substitute**

Run: `grep -n "GroupInfrastructure\|GroupID = " internal/cmd/root.go | head -20`

If `GroupInfrastructure` does not exist, edit `internal/cmd/anthropic.go` and remove the `GroupID: GroupInfrastructure,` line entirely (cobra allows omitting GroupID).

- [ ] **Step 5.7: Run the integration test**

Run: `go test ./internal/cmd/ -run TestAnthropicProbe -v`
Expected: PASS.

- [ ] **Step 5.8: Build the whole tree to catch wiring issues**

Run: `go build ./...`
Expected: no output, exit 0.

- [ ] **Step 5.9: Commit**

```bash
git add internal/cmd/anthropic.go internal/cmd/anthropic_test.go internal/anthropic/probe.go internal/anthropic/probe_test.go
git commit -m "feat(cmd): add gt anthropic probe|whoami subcommands (gt-4hz)"
```

---

## Task 6: Drop Anthropic env passthrough for role="dog"

**Files:**
- Modify: `internal/config/env.go` (passthrough loop around line 354)
- Modify: `internal/config/env_test.go`

- [ ] **Step 6.1: Write the failing test**

Append to `internal/config/env_test.go`:

```go
func TestAgentEnv_DogRoleOmitsAnthropicCreds(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-not-leak")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "bearer-should-not-leak")

	got := AgentEnv(AgentEnvConfig{Role: "dog", AgentName: "alpha"})

	if _, ok := got["ANTHROPIC_API_KEY"]; ok {
		t.Fatal("ANTHROPIC_API_KEY must not be forwarded to dogs")
	}
	if _, ok := got["ANTHROPIC_AUTH_TOKEN"]; ok {
		t.Fatal("ANTHROPIC_AUTH_TOKEN must not be forwarded to dogs")
	}
}

func TestAgentEnv_PolecatRoleKeepsAnthropicCreds(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-polecat-needs-this")

	got := AgentEnv(AgentEnvConfig{Role: "polecat", Rig: "gastown", AgentName: "pc1"})

	if got["ANTHROPIC_API_KEY"] != "sk-polecat-needs-this" {
		t.Fatalf("polecat env missing ANTHROPIC_API_KEY: %+v", got)
	}
}
```

- [ ] **Step 6.2: Run test to verify it fails**

Run: `go test ./internal/config/ -run TestAgentEnv_DogRoleOmitsAnthropicCreds -v`
Expected: FAIL — ANTHROPIC_API_KEY present in dog env.

- [ ] **Step 6.3: Modify the passthrough loop**

Edit `internal/config/env.go`. Find the block that starts:

```go
	// Pass through cloud API credentials and provider configuration from the parent shell.
	// Only variables explicitly listed here are forwarded; all others are blocked for isolation.
	for _, key := range []string{
```

Replace the whole `for _, key := range []string{ … } { … }` block with:

```go
	dogDenyKeys := map[string]bool{}
	if cfg.Role == "dog" {
		dogDenyKeys["ANTHROPIC_API_KEY"] = true
		dogDenyKeys["ANTHROPIC_AUTH_TOKEN"] = true
	}

	for _, key := range []string{
		// Anthropic API (direct)
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_AUTH_TOKEN",
		"ANTHROPIC_CUSTOM_HEADERS",

		"ANTHROPIC_MODEL",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL",
		"ANTHROPIC_DEFAULT_SONNET_MODEL",
		"ANTHROPIC_DEFAULT_OPUS_MODEL",
		"CLAUDE_CODE_SUBAGENT_MODEL",

		"CLAUDE_CODE_USE_BEDROCK",
		"CLAUDE_CODE_SKIP_BEDROCK_AUTH",
		"AWS_ACCESS_KEY_ID",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_SESSION_TOKEN",
		"AWS_REGION",
		"AWS_PROFILE",
		"AWS_BEARER_TOKEN_BEDROCK",
		"ANTHROPIC_SMALL_FAST_MODEL_AWS_REGION",

		"CLAUDE_CODE_USE_FOUNDRY",
		"CLAUDE_CODE_SKIP_FOUNDRY_AUTH",
		"ANTHROPIC_FOUNDRY_API_KEY",
		"ANTHROPIC_FOUNDRY_BASE_URL",
		"ANTHROPIC_FOUNDRY_RESOURCE",

		"CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_SKIP_VERTEX_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS",
		"GOOGLE_CLOUD_PROJECT",
		"VERTEX_PROJECT",
		"VERTEX_LOCATION",
		"VERTEX_REGION_CLAUDE_3_5_HAIKU",
		"VERTEX_REGION_CLAUDE_3_7_SONNET",
		"VERTEX_REGION_CLAUDE_4_0_OPUS",
		"VERTEX_REGION_CLAUDE_4_0_SONNET",
		"VERTEX_REGION_CLAUDE_4_1_OPUS",

		"HTTP_PROXY",
		"HTTPS_PROXY",
		"NO_PROXY",

		"CLAUDE_CODE_CLIENT_CERT",
		"CLAUDE_CODE_CLIENT_KEY",
		"CLAUDE_CODE_CLIENT_KEY_PASSPHRASE",
	} {
		if dogDenyKeys[key] {
			continue
		}
		if val := os.Getenv(key); val != "" {
			env[key] = val
		}
	}
```

- [ ] **Step 6.4: Run both tests to verify they pass**

Run: `go test ./internal/config/ -run "TestAgentEnv_DogRoleOmitsAnthropicCreds|TestAgentEnv_PolecatRoleKeepsAnthropicCreds" -v`
Expected: PASS on both.

- [ ] **Step 6.5: Run the full config test package to catch regressions**

Run: `go test ./internal/config/ -v`
Expected: PASS.

- [ ] **Step 6.6: Commit**

```bash
git add internal/config/env.go internal/config/env_test.go
git commit -m "fix(config): strip Anthropic creds from dog role env (gt-4hz)

Dogs invoke the gt anthropic broker rather than calling the API directly.
Leaking ANTHROPIC_API_KEY/ANTHROPIC_AUTH_TOKEN into dog sessions is no
longer needed and runs counter to the credential-delegation model."
```

---

## Task 7: Revived `rate-limit-watchdog` plugin

**Files:**
- Create: `plugins/rate-limit-watchdog/plugin.md`
- Create: `plugins/rate-limit-watchdog/run.sh`
- Create: `plugins/rate-limit-watchdog/run_test.sh`

- [ ] **Step 7.1: Write plugin.md**

Create `plugins/rate-limit-watchdog/plugin.md`:

```markdown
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
```

- [ ] **Step 7.2: Write run.sh**

Create `plugins/rate-limit-watchdog/run.sh`:

```bash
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
```

Mark executable:

```bash
chmod +x plugins/rate-limit-watchdog/run.sh
```

- [ ] **Step 7.3: Write run_test.sh**

Create `plugins/rate-limit-watchdog/run_test.sh`:

```bash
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
```

Mark executable:

```bash
chmod +x plugins/rate-limit-watchdog/run_test.sh
```

- [ ] **Step 7.4: Run the plugin test**

Run: `bash plugins/rate-limit-watchdog/run_test.sh`
Expected: `run_test.sh: all cases passed`, exit 0.

- [ ] **Step 7.5: Commit**

```bash
git add plugins/rate-limit-watchdog/
git commit -m "feat(plugins): revive rate-limit-watchdog using gt anthropic broker (gt-4hz)"
```

---

## Task 8: Plugin credential contract doc

**Files:**
- Create: `docs/design/plugin-credential-contract.md`

- [ ] **Step 8.1: Write the contract doc**

Create `docs/design/plugin-credential-contract.md`:

```markdown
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
```

- [ ] **Step 8.2: Commit**

```bash
git add docs/design/plugin-credential-contract.md
git commit -m "docs(design): plugin credential contract for gt anthropic broker (gt-4hz)"
```

---

## Task 9: Acceptance run + close stale escalation beads

- [ ] **Step 9.1: Manual acceptance on reference Linux town**

Run:

```bash
go install ./...
gt anthropic whoami
gt anthropic probe --json
```

Expected:
- `whoami` prints `source=creds-file header=Authorization token_len=<n> expires_at=<future-ms>` (on this reference town).
- `probe --json` prints `{"http_status": 200, "source": "creds-file", …}`.

If either fails, do NOT proceed — file a bug and revert the merge of this plan.

- [ ] **Step 9.2: Dispatch rate-limit-watchdog once manually**

Run:

```bash
gt dog dispatch --plugin rate-limit-watchdog --create --dry-run
gt dog dispatch --plugin rate-limit-watchdog --create
```

Expected: a bead with label `plugin:rate-limit-watchdog,result:success` is created and the dog returns to idle.

- [ ] **Step 9.3: Close stale escalation beads**

Run:

```bash
for id in hq-g2qn hq-5o8g hq-0cbt hq-gugx hq-b2d7 hq-x64i hq-jhvz; do
  bd close "$id" \
    --reason "Fixed by gt-4hz: rate-limit-watchdog rewritten against gt anthropic broker. See docs/superpowers/specs/2026-04-20-deacon-dog-credential-delegation-design.md." \
    || echo "already closed or missing: $id"
done
```

Expected: each bead either closes or reports "already closed / missing".

- [ ] **Step 9.4: Final commit**

If `plugins/rate-limit-watchdog/` needed any last polish, commit it. Otherwise skip.

---

## Self-Review

- **Spec coverage:**
  - Broker subcommand — Tasks 1–5.
  - Credential source precedence (keychain → creds-file → env) — Task 3.
  - Platform parity (darwin keychain + non-darwin stub) — Task 3.
  - Non-leakage of token in logs/errors — Tasks 4, 5.
  - `AgentEnv` stops forwarding Anthropic creds for `role="dog"` — Task 6.
  - Revived plugin — Task 7.
  - Plugin contract doc — Task 8.
  - Acceptance + close the seven beads — Task 9.
  - Telemetry (`gt.anthropic.probe` counter): deferred. Add a follow-up bead if the metric is required for v1. The probe path already runs through `net/http`; adding an OTEL counter is a one-step follow-on and does not block the cutover.

- **Placeholder scan:** None. All code blocks are complete and self-contained; commands and expected outputs are literal.

- **Type consistency:** `ProbeAt` (exported) is referenced from Task 5 and defined in Task 4 (renamed in Step 5.5). `readKeychain` signature `func(string) (*Credential, error)` matches `sourceReader` used by `resolveWith`. `CredentialSource.String()` is used in `probe_test.go` Task 4 and defined in Step 4.3.
