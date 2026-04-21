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
