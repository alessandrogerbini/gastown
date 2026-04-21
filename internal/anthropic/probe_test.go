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
	res, err := ProbeAt(context.Background(), srv.URL, c, 5*time.Second)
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
	if _, err := ProbeAt(context.Background(), srv.URL, c, 5*time.Second); err != ErrCredentialRejected {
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
	if _, err := ProbeAt(context.Background(), srv.URL, c, 5*time.Second); err != nil {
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
	res, err := ProbeAt(context.Background(), srv.URL, c, 5*time.Second)
	if err != nil {
		t.Fatalf("probeAt: %v", err)
	}
	if strings.Contains(res.Source.String(), "SECRET") {
		t.Fatal("source contains token")
	}
}
