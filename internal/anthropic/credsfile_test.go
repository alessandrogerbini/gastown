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
