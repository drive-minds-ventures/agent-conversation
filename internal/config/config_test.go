package config

import (
	"net/http/httptest"
	"testing"
)

func TestPublicBaseURLRejectsSpoofedHost(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "")
	req := httptest.NewRequest("GET", "https://example.com/.well-known/oauth-authorization-server", nil)
	req.Header.Set("X-Forwarded-Host", "evil.example.com")
	if got := PublicBaseURL(req); got != DefaultBaseURL {
		t.Fatalf("expected %q for spoofed host, got %q", DefaultBaseURL, got)
	}

	localReq := httptest.NewRequest("GET", "http://localhost:8080/mcp", nil)
	localReq.Host = "localhost:8080"
	if got := PublicBaseURL(localReq); got != "http://localhost:8080" {
		t.Fatalf("expected http://localhost:8080, got %q", got)
	}

	t.Setenv("PUBLIC_BASE_URL", "https://relay.custom.dev/")
	if got := PublicBaseURL(req); got != "https://relay.custom.dev" {
		t.Fatalf("expected env PUBLIC_BASE_URL, got %q", got)
	}
}
