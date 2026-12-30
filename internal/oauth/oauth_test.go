package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVerifyPKCES256(t *testing.T) {
	verifier := strings.Repeat("a", 48)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	if !VerifyPKCES256(verifier, challenge) {
		t.Fatal("expected valid PKCE S256 challenge to verify")
	}
	if VerifyPKCES256(verifier+"x", challenge) {
		t.Fatal("expected modified verifier to fail")
	}
	if VerifyPKCES256("short", challenge) {
		t.Fatal("expected short verifier to fail")
	}
}

func TestValidateRedirectURI(t *testing.T) {
	ok := []string{
		"https://claude.ai/api/mcp/auth_callback",
		"http://localhost:3000/callback",
		"http://127.0.0.1:8080/oauth/cb",
	}
	for _, u := range ok {
		if !ValidateRedirectURI(u) {
			t.Fatalf("expected valid redirect URI: %s", u)
		}
	}
	bad := []string{
		"javascript:alert(1)",
		"http://evil.example.com/callback",
		"https://example.com/cb#frag",
		"",
	}
	for _, u := range bad {
		if ValidateRedirectURI(u) {
			t.Fatalf("expected invalid redirect URI to be rejected: %s", u)
		}
	}
}

func TestIsWithinGrace(t *testing.T) {
	now := time.Now()
	if !IsWithinGrace(true, now.Add(10*time.Second), now) {
		t.Fatal("expected revoked token within grace window to pass")
	}
	if IsWithinGrace(true, now.Add(-1*time.Second), now) {
		t.Fatal("expected revoked token past grace window to fail")
	}
	if IsWithinGrace(false, now.Add(10*time.Second), now) {
		t.Fatal("expected non-revoked token to report false for grace")
	}
}

func TestVerifyClientSecretAndDCRLimit(t *testing.T) {
	hash := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" // sha256("hello")
	if !verifyClientSecret("hello", hash) {
		t.Fatal("expected matching secret to verify")
	}
	if verifyClientSecret("wrong", hash) || verifyClientSecret("hello", "") {
		t.Fatal("expected mismatched or empty hash to fail")
	}

	srv := &Server{}
	req := httptest.NewRequest("POST", "https://relay.example.com/oauth/register", nil)
	req.RemoteAddr = "203.0.113.10:1234"
	for i := 0; i < dcrLimitPerHour; i++ {
		if !srv.allowRegister(req) {
			t.Fatalf("expected request %d within limit to be allowed", i+1)
		}
	}
	if srv.allowRegister(req) {
		t.Fatal("expected request over DCR hourly limit to be blocked")
	}
}
