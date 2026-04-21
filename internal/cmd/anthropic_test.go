package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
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
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs([]string{"anthropic", "probe", "--json"})
	if err := rootCmd.Execute(); err != nil {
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
