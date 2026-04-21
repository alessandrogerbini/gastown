package anthropic

import "errors"

type CredentialSource string

const (
	SourceKeychain     CredentialSource = "keychain"
	SourceCredsFile    CredentialSource = "creds-file"
	SourceEnvAuthToken CredentialSource = "env-auth-token"
	SourceEnvAPIKey    CredentialSource = "env-api-key"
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
	HTTPStatus       int               `json:"http_status"`
	Source           CredentialSource  `json:"source"`
	RateLimitHeaders map[string]string `json:"rate_limit_headers,omitempty"`
	RoundTripMillis  int64             `json:"round_trip_ms"`
}

var (
	ErrNoCredential       = errors.New("anthropic: no credential found (no account configured and no env key set)")
	ErrCredentialRejected = errors.New("anthropic: credential rejected by API (HTTP 401)")
)

func (s CredentialSource) String() string { return string(s) }
