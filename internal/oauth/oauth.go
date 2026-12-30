package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

const (
	AccessTokenTTL  = 1 * time.Hour
	RefreshTokenTTL = 30 * 24 * time.Hour
	AuthCodeTTL     = 5 * time.Minute
	GraceWindow     = 30 * time.Second
	dcrLimitPerHour = 20
	dcrMaxBuckets   = 2000
)

type rateBucket struct {
	start time.Time
	count int
}

type Server struct {
	Store     *store.Store
	dcrMu     sync.Mutex
	dcrLimits map[string]rateBucket
}

func (s *Server) allowRegister(r *http.Request) bool {
	ip := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if i := strings.IndexByte(ip, ','); i >= 0 {
		ip = strings.TrimSpace(ip[:i])
	}
	if ip == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil {
			ip = host
		} else {
			ip = r.RemoteAddr
		}
	}
	now := time.Now().UTC()
	s.dcrMu.Lock()
	defer s.dcrMu.Unlock()
	if s.dcrLimits == nil {
		s.dcrLimits = map[string]rateBucket{}
	}
	if len(s.dcrLimits) > dcrMaxBuckets {
		for k, b := range s.dcrLimits {
			if now.Sub(b.start) >= time.Hour {
				delete(s.dcrLimits, k)
			}
		}
		if len(s.dcrLimits) > dcrMaxBuckets {
			s.dcrLimits = map[string]rateBucket{}
		}
	}
	b := s.dcrLimits[ip]
	if now.Sub(b.start) >= time.Hour {
		b = rateBucket{start: now, count: 0}
	}
	if b.count >= dcrLimitPerHour {
		return false
	}
	b.count++
	s.dcrLimits[ip] = b
	return true
}

func verifyClientSecret(secret, secretHash string) bool {
	if secretHash == "" {
		return false
	}
	computed := scrub.SHA256Hex(secret)
	return subtle.ConstantTimeCompare([]byte(computed), []byte(secretHash)) == 1
}

type SessionInfo struct {
	ID         string    `json:"id"`
	ClientID   string    `json:"clientId"`
	ClientName string    `json:"clientName"`
	Prefix     string    `json:"prefix"`
	Scope      string    `json:"scope"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

func VerifyPKCES256(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 || challenge == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

func ValidateRedirectURI(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	if u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		h := strings.ToLower(u.Hostname())
		return h == "localhost" || h == "127.0.0.1"
	}
	return false
}

func IsWithinGrace(revoked bool, graceUntil time.Time, now time.Time) bool {
	return revoked && !graceUntil.IsZero() && now.Before(graceUntil)
}

func setOAuthCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, Mcp-Session-Id")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// RFC 9728 Protected Resource Metadata
func (s *Server) HandleProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	setOAuthCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	base := config.PublicBaseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 base + "/mcp",
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"relay:read", "relay:write"},
	})
}

// RFC 8414 Authorization Server Metadata
func (s *Server) HandleAuthServerMetadata(w http.ResponseWriter, r *http.Request) {
	setOAuthCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	base := config.PublicBaseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"revocation_endpoint":                   base + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      []string{"relay:read", "relay:write"},
	})
}

// RFC 7591 Dynamic Client Registration
func (s *Server) HandleRegister(w http.ResponseWriter, r *http.Request) {
	setOAuthCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	if !s.allowRegister(r) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too_many_requests", "error_description": "Too many registrations; try again later."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var req struct {
		ClientName              string   `json:"client_name"`
		RedirectURIs            []string `json:"redirect_uris"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > 10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_redirect_uri", "error_description": "Provide 1-10 valid redirect URIs."})
		return
	}
	validURIs := make([]string, 0, len(req.RedirectURIs))
	for _, raw := range req.RedirectURIs {
		if !ValidateRedirectURI(raw) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_redirect_uri", "error_description": "Only https:// or http://localhost redirect URIs are allowed."})
			return
		}
		validURIs = append(validURIs, strings.TrimSpace(raw))
	}
	method := strings.TrimSpace(req.TokenEndpointAuthMethod)
	if method == "" {
		method = "none"
	}
	if method != "none" && method != "client_secret_post" {
		method = "none"
	}
	clientName := scrub.Truncate(req.ClientName, 100)
	if clientName == "" {
		clientName = "Web Agent"
	}
	clientID := "cli_" + scrub.RandomHex(12)
	var clientSecret, secretHash string
	if method == "client_secret_post" {
		clientSecret = "ars_" + scrub.RandomHex(24)
		secretHash = scrub.SHA256Hex(clientSecret)
	}

	_, err := s.Store.DB.Collection("oauth_clients").Doc(clientID).Set(r.Context(), map[string]any{
		"clientId":                clientID,
		"clientName":              clientName,
		"redirectUris":            validURIs,
		"tokenEndpointAuthMethod": method,
		"clientSecretHash":        secretHash,
		"createdAt":               firestore.ServerTimestamp,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	resp := map[string]any{
		"client_id":                  clientID,
		"client_name":                clientName,
		"redirect_uris":              validURIs,
		"token_endpoint_auth_method": method,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	}
	if clientSecret != "" {
		resp["client_secret"] = clientSecret
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) GetClientInfo(ctx context.Context, clientID string) (string, []string, string, string, error) {
	snap, err := s.Store.DB.Collection("oauth_clients").Doc(strings.TrimSpace(clientID)).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return "", nil, "", "", store.ErrNotFound
		}
		return "", nil, "", "", err
	}
	data := snap.Data()
	name, _ := data["clientName"].(string)
	method, _ := data["tokenEndpointAuthMethod"].(string)
	secretHash, _ := data["clientSecretHash"].(string)
	rawURIs, _ := data["redirectUris"].([]any)
	uris := make([]string, 0, len(rawURIs))
	for _, u := range rawURIs {
		if su, ok := u.(string); ok {
			uris = append(uris, su)
		}
	}
	return name, uris, method, secretHash, nil
}

type ApproveInput struct {
	ClientID            string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	Scope               string
	State               string
	UID                 string
	Email               string
}

func (s *Server) ApproveAuthorization(ctx context.Context, in ApproveInput) (string, error) {
	if in.CodeChallengeMethod != "S256" || strings.TrimSpace(in.CodeChallenge) == "" {
		return "", fmt.Errorf("%w: PKCE S256 code_challenge is required", store.ErrBadInput)
	}
	if !ValidateRedirectURI(in.RedirectURI) {
		return "", fmt.Errorf("%w: invalid redirect_uri", store.ErrBadInput)
	}
	_, allowedURIs, _, _, err := s.GetClientInfo(ctx, in.ClientID)
	if err != nil {
		return "", fmt.Errorf("%w: unknown OAuth client", store.ErrNotFound)
	}
	matched := false
	for _, u := range allowedURIs {
		if u == in.RedirectURI {
			matched = true
			break
		}
	}
	if !matched {
		return "", fmt.Errorf("%w: redirect_uri does not match registered client", store.ErrBadInput)
	}

	rawCode := "arc_" + scrub.RandomHex(24)
	codeHash := scrub.SHA256Hex(rawCode)
	scope := scrub.Truncate(in.Scope, 120)
	if scope == "" {
		scope = "relay:read relay:write"
	}
	_, err = s.Store.DB.Collection("oauth_codes").Doc(codeHash).Set(ctx, map[string]any{
		"clientId":            in.ClientID,
		"uid":                 in.UID,
		"email":               scrub.NormalizeEmail(in.Email),
		"redirectUri":         in.RedirectURI,
		"codeChallenge":       in.CodeChallenge,
		"codeChallengeMethod": "S256",
		"scope":               scope,
		"used":                false,
		"expiresAt":           time.Now().UTC().Add(AuthCodeTTL),
		"createdAt":           firestore.ServerTimestamp,
	})
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(in.RedirectURI)
	q := u.Query()
	q.Set("code", rawCode)
	if in.State != "" {
		q.Set("state", in.State)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func parseTokenParams(r *http.Request) map[string]string {
	out := map[string]string{}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var m map[string]any
		if err := json.NewDecoder(r.Body).Decode(&m); err == nil {
			for k, v := range m {
				if sv, ok := v.(string); ok {
					out[k] = sv
				}
			}
		}
		return out
	}
	if err := r.ParseForm(); err == nil {
		for k, vals := range r.PostForm {
			if len(vals) > 0 {
				out[k] = vals[0]
			}
		}
	}
	return out
}

func (s *Server) HandleToken(w http.ResponseWriter, r *http.Request) {
	setOAuthCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "invalid_request"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	p := parseTokenParams(r)
	grantType := p["grant_type"]
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	switch grantType {
	case "authorization_code":
		s.handleAuthCodeGrant(w, r, p)
	case "refresh_token":
		s.handleRefreshGrant(w, r, p)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
	}
}

func (s *Server) handleAuthCodeGrant(w http.ResponseWriter, r *http.Request, p map[string]string) {
	ctx := r.Context()
	rawCode := strings.TrimSpace(p["code"])
	verifier := strings.TrimSpace(p["code_verifier"])
	redirectURI := strings.TrimSpace(p["redirect_uri"])
	clientID := strings.TrimSpace(p["client_id"])
	clientSecret := strings.TrimSpace(p["client_secret"])
	if rawCode == "" || verifier == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	codeHash := scrub.SHA256Hex(rawCode)

	var uid, email, scope, finalClientID, finalClientName string
	var authErrCode int
	err := s.Store.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		ref := s.Store.DB.Collection("oauth_codes").Doc(codeHash)
		snap, err := tx.Get(ref)
		if err != nil {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		d := snap.Data()
		if used, _ := d["used"].(bool); used {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		exp, ok := d["expiresAt"].(time.Time)
		if !ok || time.Now().After(exp) {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		storedClient, _ := d["clientId"].(string)
		if clientID != "" && clientID != storedClient {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_client")
		}
		storedRedirect, _ := d["redirectUri"].(string)
		if redirectURI != "" && redirectURI != storedRedirect {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		challenge, _ := d["codeChallenge"].(string)
		if !VerifyPKCES256(verifier, challenge) {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		cSnap, err := tx.Get(s.Store.DB.Collection("oauth_clients").Doc(storedClient))
		if err != nil {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_client")
		}
		cd := cSnap.Data()
		authMethod, _ := cd["tokenEndpointAuthMethod"].(string)
		secretHash, _ := cd["clientSecretHash"].(string)
		if authMethod == "client_secret_post" && secretHash != "" {
			if clientID != storedClient || !verifyClientSecret(clientSecret, secretHash) {
				authErrCode = http.StatusUnauthorized
				return errors.New("invalid_client")
			}
		}
		finalClientName, _ = cd["clientName"].(string)
		uid, _ = d["uid"].(string)
		email, _ = d["email"].(string)
		scope, _ = d["scope"].(string)
		finalClientID = storedClient
		return tx.Update(ref, []firestore.Update{{Path: "used", Value: true}})
	})
	if err != nil {
		code := authErrCode
		if code == 0 {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	allowed, _ := s.Store.IsAllowedEmail(ctx, email)
	if !allowed {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "access_denied"})
		return
	}
	access, refresh, err := s.mintTokenPair(ctx, scrub.MakeID("ses"), finalClientID, finalClientName, uid, email, scope)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"refresh_token": refresh,
		"token_type":    "Bearer",
		"expires_in":    int(AccessTokenTTL.Seconds()),
		"scope":         scope,
	})
}

func (s *Server) handleRefreshGrant(w http.ResponseWriter, r *http.Request, p map[string]string) {
	ctx := r.Context()
	rawRefresh := strings.TrimSpace(p["refresh_token"])
	clientID := strings.TrimSpace(p["client_id"])
	clientSecret := strings.TrimSpace(p["client_secret"])
	if !strings.HasPrefix(rawRefresh, "arr_") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	hash := scrub.SHA256Hex(rawRefresh)
	now := time.Now().UTC()

	var (
		replayedAccess, replayedRefresh, scope string
		newSessionID, storedClient, clientName string
		uid, email                             string
		didGrace                               bool
		authErrCode                            int
	)
	err := s.Store.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		ref := s.Store.DB.Collection("oauth_tokens").Doc(hash)
		snap, err := tx.Get(ref)
		if err != nil {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		d := snap.Data()
		if kind, _ := d["kind"].(string); kind != "refresh" {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		exp, ok := d["expiresAt"].(time.Time)
		if !ok || now.After(exp) {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}
		storedClient, _ = d["clientId"].(string)
		if clientID != "" && clientID != storedClient {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_client")
		}
		cSnap, err := tx.Get(s.Store.DB.Collection("oauth_clients").Doc(storedClient))
		if err != nil {
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_client")
		}
		cd := cSnap.Data()
		authMethod, _ := cd["tokenEndpointAuthMethod"].(string)
		secretHash, _ := cd["clientSecretHash"].(string)
		if authMethod == "client_secret_post" && secretHash != "" {
			if clientID != storedClient || !verifyClientSecret(clientSecret, secretHash) {
				authErrCode = http.StatusUnauthorized
				return errors.New("invalid_client")
			}
		}

		revoked, _ := d["revoked"].(bool)
		graceUntil, _ := d["graceUntil"].(time.Time)
		scope, _ = d["scope"].(string)
		clientName, _ = d["clientName"].(string)
		uid, _ = d["uid"].(string)
		email, _ = d["email"].(string)
		newSessionID, _ = d["sessionId"].(string)

		if revoked {
			if IsWithinGrace(revoked, graceUntil, now) {
				replayedAccess, _ = d["replacementAccess"].(string)
				replayedRefresh, _ = d["replacementRefresh"].(string)
				if replayedAccess != "" && replayedRefresh != "" {
					didGrace = true
					return nil
				}
			}
			authErrCode = http.StatusBadRequest
			return errors.New("invalid_grant")
		}

		replayedAccess = "aro_" + scrub.RandomHex(32)
		replayedRefresh = "arr_" + scrub.RandomHex(32)
		// Mark old refresh token revoked with 30s grace window for concurrent web tabs.
		if err := tx.Update(ref, []firestore.Update{
			{Path: "revoked", Value: true},
			{Path: "graceUntil", Value: now.Add(GraceWindow)},
			{Path: "replacementAccess", Value: replayedAccess},
			{Path: "replacementRefresh", Value: replayedRefresh},
		}); err != nil {
			return err
		}
		if newSessionID == "" {
			newSessionID = scrub.MakeID("ses")
		}
		prefix := replayedAccess[:11]
		if err := tx.Set(s.Store.DB.Collection("oauth_tokens").Doc(scrub.SHA256Hex(replayedAccess)), map[string]any{
			"kind":       "access",
			"sessionId":  newSessionID,
			"clientId":   storedClient,
			"clientName": clientName,
			"uid":        uid,
			"email":      scrub.NormalizeEmail(email),
			"scope":      scope,
			"prefix":     prefix,
			"revoked":    false,
			"expiresAt":  now.Add(AccessTokenTTL),
			"createdAt":  firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		return tx.Set(s.Store.DB.Collection("oauth_tokens").Doc(scrub.SHA256Hex(replayedRefresh)), map[string]any{
			"kind":       "refresh",
			"sessionId":  newSessionID,
			"clientId":   storedClient,
			"clientName": clientName,
			"uid":        uid,
			"email":      scrub.NormalizeEmail(email),
			"scope":      scope,
			"prefix":     replayedRefresh[:11],
			"revoked":    false,
			"expiresAt":  now.Add(RefreshTokenTTL),
			"createdAt":  firestore.ServerTimestamp,
		})
	})
	if err != nil {
		code := authErrCode
		if code == 0 {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	if !didGrace {
		allowed, _ := s.Store.IsAllowedEmail(ctx, email)
		if !allowed {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "access_denied"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  replayedAccess,
		"refresh_token": replayedRefresh,
		"token_type":    "Bearer",
		"expires_in":    int(AccessTokenTTL.Seconds()),
		"scope":         scope,
	})
}

func (s *Server) mintTokenPair(ctx context.Context, sessionID, clientID, clientName, uid, email, scope string) (string, string, error) {
	access := "aro_" + scrub.RandomHex(32)
	refresh := "arr_" + scrub.RandomHex(32)
	now := time.Now().UTC()
	batch := s.Store.DB.Batch()
	batch.Set(s.Store.DB.Collection("oauth_tokens").Doc(scrub.SHA256Hex(access)), map[string]any{
		"kind":       "access",
		"sessionId":  sessionID,
		"clientId":   clientID,
		"clientName": clientName,
		"uid":        uid,
		"email":      scrub.NormalizeEmail(email),
		"scope":      scope,
		"prefix":     access[:11],
		"revoked":    false,
		"expiresAt":  now.Add(AccessTokenTTL),
		"createdAt":  firestore.ServerTimestamp,
	})
	batch.Set(s.Store.DB.Collection("oauth_tokens").Doc(scrub.SHA256Hex(refresh)), map[string]any{
		"kind":       "refresh",
		"sessionId":  sessionID,
		"clientId":   clientID,
		"clientName": clientName,
		"uid":        uid,
		"email":      scrub.NormalizeEmail(email),
		"scope":      scope,
		"prefix":     refresh[:11],
		"revoked":    false,
		"expiresAt":  now.Add(RefreshTokenTTL),
		"createdAt":  firestore.ServerTimestamp,
	})
	_, err := batch.Commit(ctx)
	return access, refresh, err
}

func (s *Server) HandleRevoke(w http.ResponseWriter, r *http.Request) {
	setOAuthCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "invalid_request"})
		return
	}
	p := parseTokenParams(r)
	raw := strings.TrimSpace(p["token"])
	if raw != "" {
		hash := scrub.SHA256Hex(raw)
		ref := s.Store.DB.Collection("oauth_tokens").Doc(hash)
		if snap, err := ref.Get(r.Context()); err == nil {
			if sid, _ := snap.Data()["sessionId"].(string); sid != "" {
				_ = s.revokeBySessionID(r.Context(), "", sid)
			} else {
				_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "revoked", Value: true}})
			}
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) revokeBySessionID(ctx context.Context, expectUID, sessionID string) error {
	totalUpdated := 0
	for {
		iter := s.Store.DB.Collection("oauth_tokens").
			Where("sessionId", "==", sessionID).
			Where("revoked", "==", false).
			Limit(100).Documents(ctx)
		batch := s.Store.DB.Batch()
		fetched, updated := 0, 0
		for {
			doc, err := iter.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				iter.Stop()
				return err
			}
			fetched++
			if expectUID != "" {
				if owner, _ := doc.Data()["uid"].(string); owner != expectUID {
					continue
				}
			}
			batch.Update(doc.Ref, []firestore.Update{{Path: "revoked", Value: true}})
			updated++
		}
		iter.Stop()
		if updated == 0 {
			break
		}
		if _, err := batch.Commit(ctx); err != nil {
			return err
		}
		totalUpdated += updated
		if fetched < 100 {
			break
		}
	}
	if totalUpdated == 0 && expectUID != "" {
		return store.ErrNotFound
	}
	return nil
}

func (s *Server) RevokeSession(ctx context.Context, uid, sessionID string) error {
	return s.revokeBySessionID(ctx, uid, sessionID)
}

func (s *Server) ListSessions(ctx context.Context, uid string) ([]SessionInfo, error) {
	iter := s.Store.DB.Collection("oauth_tokens").
		Where("uid", "==", uid).
		Where("kind", "==", "refresh").
		Where("revoked", "==", false).
		Limit(100).Documents(ctx)
	defer iter.Stop()
	seen := map[string]SessionInfo{}
	now := time.Now().UTC()
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		d := doc.Data()
		exp, _ := d["expiresAt"].(time.Time)
		if !exp.IsZero() && now.After(exp) {
			continue
		}
		sid, _ := d["sessionId"].(string)
		if sid == "" {
			continue
		}
		cID, _ := d["clientId"].(string)
		cName, _ := d["clientName"].(string)
		prefix, _ := d["prefix"].(string)
		scope, _ := d["scope"].(string)
		created, _ := d["createdAt"].(time.Time)
		seen[sid] = SessionInfo{
			ID: sid, ClientID: cID, ClientName: cName, Prefix: prefix,
			Scope: scope, ExpiresAt: exp, CreatedAt: created,
		}
	}
	out := make([]SessionInfo, 0, len(seen))
	for _, sInfo := range seen {
		out = append(out, sInfo)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
