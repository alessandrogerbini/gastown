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
