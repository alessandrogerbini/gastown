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
