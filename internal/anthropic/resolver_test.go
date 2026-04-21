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
