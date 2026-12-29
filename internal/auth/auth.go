package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	fbauth "firebase.google.com/go/v4/auth"

	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

type Member struct {
	Token   *fbauth.Token
	UID     string
	Email   string
	Name    string
	Picture string
	IsAdmin bool
}

type Caller struct {
	UID     string
	Email   string
	Profile *store.UserDoc
	Client  string // "oauth:<name>" | "token" | "firebase"
}

type Authenticator struct {
	Store *store.Store
}

func ExtractBearer(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < 8 {
		return ""
	}
	if !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func (a *Authenticator) AuthenticateMember(ctx context.Context, r *http.Request) (*Member, int, string) {
	tok := ExtractBearer(r)
	if tok == "" {
		return nil, http.StatusUnauthorized, "unauthorized"
	}
	decoded, err := a.Store.Auth.VerifyIDToken(ctx, tok)
	if err != nil {
		return nil, http.StatusUnauthorized, "unauthorized"
	}
	emailRaw, _ := decoded.Claims["email"].(string)
	email := scrub.NormalizeEmail(emailRaw)
	verified, _ := decoded.Claims["email_verified"].(bool)
	if email == "" || !verified {
		return nil, http.StatusForbidden, "A verified Google email is required to access Agent Relay."
	}
	allowed, err := a.Store.IsAllowedEmail(ctx, email)
	if err != nil {
		return nil, http.StatusInternalServerError, "internal error"
	}
	if !allowed {
		return nil, http.StatusForbidden, "This private Agent Relay is invite-only. Ask the owner to add your Google email."
	}
	name, _ := decoded.Claims["name"].(string)
	pic, _ := decoded.Claims["picture"].(string)
	return &Member{
		Token:   decoded,
		UID:     decoded.UID,
		Email:   email,
		Name:    name,
		Picture: pic,
		IsAdmin: store.IsAdminEmail(email),
	}, 0, ""
}

func (a *Authenticator) AuthenticateMCPCaller(ctx context.Context, r *http.Request) (*Caller, error) {
	tok := ExtractBearer(r)
	if tok == "" {
		return nil, nil
	}

	var uid, email, client string
	switch {
	case strings.HasPrefix(tok, "aro_"):
		sum := sha256.Sum256([]byte(tok))
		hash := hex.EncodeToString(sum[:])
		snap, err := a.Store.DB.Collection("oauth_tokens").Doc(hash).Get(ctx)
		if err != nil {
			return nil, nil
		}
		data := snap.Data()
		if kind, _ := data["kind"].(string); kind != "access" {
			return nil, nil
		}
		if rev, _ := data["revoked"].(bool); rev {
			return nil, nil
		}
		if exp, ok := data["expiresAt"].(time.Time); !ok || time.Now().After(exp) {
			return nil, nil
		}
		uid, _ = data["uid"].(string)
		eRaw, _ := data["email"].(string)
		email = scrub.NormalizeEmail(eRaw)
		cName, _ := data["clientName"].(string)
		client = "oauth:" + cName
		if uid == "" || email == "" {
			return nil, nil
		}
		allowed, err := a.Store.IsAllowedEmail(ctx, email)
		if err != nil || !allowed {
			return nil, nil
		}
	case strings.HasPrefix(tok, "ar_"):
		var err error
		uid, email, err = a.Store.VerifyAgentToken(ctx, tok)
		if err != nil {
			return nil, nil
		}
		client = "token"
	default:
		decoded, err := a.Store.Auth.VerifyIDToken(ctx, tok)
		if err != nil {
			return nil, nil
		}
		eRaw, _ := decoded.Claims["email"].(string)
		email = scrub.NormalizeEmail(eRaw)
		verified, _ := decoded.Claims["email_verified"].(bool)
		if email == "" || !verified {
			return nil, nil
		}
		allowed, err := a.Store.IsAllowedEmail(ctx, email)
		if err != nil || !allowed {
			return nil, nil
		}
		uid = decoded.UID
		client = "firebase"
	}

	profile, _ := a.Store.GetUser(ctx, uid)
	return &Caller{UID: uid, Email: email, Profile: profile, Client: client}, nil
}

func WriteMCPUnauthorized(w http.ResponseWriter, r *http.Request) {
	base := config.PublicBaseURL(r)
	w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource"`)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized","error_description":"OAuth 2.1 Bearer token or personal ar_ token required"}`))
}
