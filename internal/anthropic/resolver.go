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
