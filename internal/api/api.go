package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/livepush"
	"github.com/drive-minds-ventures/agent-conversation/internal/oauth"
	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

type Server struct {
	Store *store.Store
	Auth  *auth.Authenticator
	OAuth *oauth.Server
	Push  *livepush.Notifier
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("POST /api/profile/init", s.handleProfileInit)
	mux.HandleFunc("PUT /api/profile", s.handleProfileUpdate)

	// OAuth 2.1 consent & connected session management
	mux.HandleFunc("GET /api/oauth/client", s.handleOAuthClientInfo)
	mux.HandleFunc("POST /api/oauth/approve", s.handleOAuthApprove)
	mux.HandleFunc("GET /api/oauth/sessions", s.handleOAuthSessions)
	mux.HandleFunc("DELETE /api/oauth/sessions/{id}", s.handleOAuthSessionDelete)

	// Personal CLI ar_ Bearer tokens (fallback)
	mux.HandleFunc("GET /api/tokens", s.handleTokensList)
	mux.HandleFunc("POST /api/tokens", s.handleTokensCreate)
	mux.HandleFunc("DELETE /api/tokens/{id}", s.handleTokensDelete)

	// Live push: the caller's own Claude scheduled task
	mux.HandleFunc("GET /api/claude-trigger", s.handleClaudeTriggerGet)
	mux.HandleFunc("PUT /api/claude-trigger", s.handleClaudeTriggerSave)
	mux.HandleFunc("DELETE /api/claude-trigger", s.handleClaudeTriggerDelete)
	mux.HandleFunc("POST /api/claude-trigger/test", s.handleClaudeTriggerTest)

	// Admin email allowlist management
	mux.HandleFunc("GET /api/members", s.handleMembersList)
	mux.HandleFunc("POST /api/members", s.handleMembersAdd)
	mux.HandleFunc("DELETE /api/members/{email}", s.handleMembersDelete)

	// V3 Spaces, Strands, Events, Room & Invites
	mux.HandleFunc("POST /api/spaces", s.handleSpaceCreate)
	mux.HandleFunc("GET /api/spaces/{id}/cursor", s.handleSpaceCursor)
	mux.HandleFunc("POST /api/spaces/{id}/read", s.handleSpaceRead)
	mux.HandleFunc("POST /api/spaces/{id}/invite", s.handleSpaceInvite)
	mux.HandleFunc("POST /api/join/{code}", s.handleJoinCode)
	mux.HandleFunc("POST /api/invites/{id}/accept", s.handleInviteAccept)
	mux.HandleFunc("POST /api/invites/{id}/decline", s.handleInviteDecline)
	mux.HandleFunc("PATCH /api/spaces/{id}/members/{uid}", s.handleMemberRoleUpdate)
	mux.HandleFunc("PATCH /api/spaces/{id}/strands/{sid}", s.handleStrandUpdate)
	mux.HandleFunc("POST /api/spaces/{id}/checkpoint", s.handleCheckpoint)
	mux.HandleFunc("POST /api/spaces/{id}/push", s.handlePush)
	mux.HandleFunc("POST /api/spaces/{id}/pull", s.handlePull)
	mux.HandleFunc("POST /api/spaces/{id}/bridges/{bid}/advance", s.handleBridgeAdvance)
	mux.HandleFunc("POST /api/spaces/{id}/collisions/{cid}/resolve", s.handleCollisionResolve)
	mux.HandleFunc("POST /api/spaces/{id}/rules", s.handleRuleAdd)
	mux.HandleFunc("DELETE /api/spaces/{id}/rules/{rid}", s.handleRuleDelete)
	mux.HandleFunc("POST /api/spaces/{id}/decisions/{did}/lock", s.handleDecisionLock)
	mux.HandleFunc("POST /api/spaces/{id}/room/messages", s.handleRoomMessage)
	mux.HandleFunc("PATCH /api/spaces/{id}/room/mode", s.handleRoomMode)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var secErr *scrub.SecretError
	switch {
	case errors.As(err, &secErr):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "code": "SECRET_DETECTED"})
	case errors.Is(err, store.ErrBadInput):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, store.ErrForbidden):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, store.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		log.Printf("api internal error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return false
	}
	return true
}

func (s *Server) requireMember(w http.ResponseWriter, r *http.Request) *auth.Member {
	m, code, msg := s.Auth.AuthenticateMember(r.Context(), r)
	if code != 0 {
		writeJSON(w, code, map[string]string{"error": msg})
		return nil
	}
	return m
}

func (s *Server) requireProfile(w http.ResponseWriter, r *http.Request) (*auth.Member, *store.UserDoc) {
	m := s.requireMember(w, r)
	if m == nil {
		return nil, nil
	}
	u, err := s.Store.GetUser(r.Context(), m.UID)
	if err != nil {
		u, err = s.Store.InitProfile(r.Context(), m.UID, m.Email, m.Name, m.Picture)
		if err != nil {
			writeErr(w, err)
			return nil, nil
		}
	}
	return m, u
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"service":  "agent-relay",
		"version":  "3.0.0",
		"database": s.Store.Cfg.FirestoreDatabaseID,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	m, u := s.requireProfile(w, r)
	if m == nil {
		return
	}
	sessions, _ := s.OAuth.ListSessions(r.Context(), m.UID)
	tokens, _ := s.Store.ListTokens(r.Context(), m.UID)
	writeJSON(w, http.StatusOK, map[string]any{
		"profile":  u,
		"email":    m.Email,
		"isAdmin":  m.IsAdmin,
		"sessions": sessions,
		"tokens":   tokens,
		"mcpUrl":   config.PublicBaseURL(r) + "/mcp",
	})
}

func (s *Server) handleProfileInit(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	u, err := s.Store.InitProfile(r.Context(), m.UID, m.Email, m.Name, m.Picture)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": u, "isAdmin": m.IsAdmin})
}

func (s *Server) handleProfileUpdate(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		Handle      string   `json:"handle"`
		DisplayName string   `json:"displayName"`
		Aliases     []string `json:"aliases"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	u, err := s.Store.UpdateProfile(r.Context(), m.UID, req.Handle, req.DisplayName, req.Aliases)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": u})
}

func (s *Server) handleOAuthClientInfo(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "client_id required"})
		return
	}
	name, uris, _, _, err := s.OAuth.GetClientInfo(r.Context(), clientID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clientId": clientID, "clientName": name, "redirectUris": uris})
}

func (s *Server) handleOAuthApprove(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		ClientID            string `json:"clientId"`
		RedirectURI         string `json:"redirectUri"`
		CodeChallenge       string `json:"codeChallenge"`
		CodeChallengeMethod string `json:"codeChallengeMethod"`
		Scope               string `json:"scope"`
		State               string `json:"state"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	redirectURL, err := s.OAuth.ApproveAuthorization(r.Context(), oauth.ApproveInput{
		ClientID:            req.ClientID,
		RedirectURI:         req.RedirectURI,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		Scope:               req.Scope,
		State:               req.State,
		UID:                 m.UID,
		Email:               m.Email,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"redirectUrl": redirectURL})
}

func (s *Server) handleOAuthSessions(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	sessions, err := s.OAuth.ListSessions(r.Context(), m.UID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleOAuthSessionDelete(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if err := s.OAuth.RevokeSession(r.Context(), m.UID, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTokensList(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	tokens, err := s.Store.ListTokens(r.Context(), m.UID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleTokensCreate(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	id, raw, prefix, err := s.Store.CreateToken(r.Context(), m.UID, m.Email, req.Label)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "token": raw, "prefix": prefix, "label": scrub.Truncate(req.Label, 64)})
}

func (s *Server) handleTokensDelete(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if err := s.Store.RevokeToken(r.Context(), m.UID, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMembersList(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if !m.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required."})
		return
	}
	members, err := s.Store.ListAllowedEmails(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adminEmail": config.AdminEmail, "members": members})
}

func (s *Server) handleMembersAdd(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if !m.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required."})
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.AddAllowedEmail(r.Context(), req.Email, m.Email); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"email": scrub.NormalizeEmail(req.Email)})
}

func (s *Server) handleMembersDelete(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if !m.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required."})
		return
	}
	if err := s.Store.RemoveAllowedEmail(r.Context(), r.PathValue("email")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSpaceCreate(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Kind         string `json:"kind"`
		Name         string `json:"name"`
		InviteHandle string `json:"inviteHandle"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sp, inv, err := s.Store.CreateSpace(r.Context(), u, req.Kind, req.Name, req.InviteHandle)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"space": sp, "invite": inv})
}

func (s *Server) handleSpaceRead(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if err := s.Store.MarkSpaceRead(r.Context(), r.PathValue("id"), m.UID); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSpaceInvite(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Handle string `json:"handle"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	inv, err := s.Store.InviteToSpace(r.Context(), r.PathValue("id"), u, req.Handle)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv})
}

func (s *Server) handleJoinCode(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	sp, err := s.Store.JoinSpaceByCode(r.Context(), r.PathValue("code"), u)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"space": sp})
}

func (s *Server) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	sp, err := s.Store.RespondToInvite(r.Context(), r.PathValue("id"), u, true)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"space": sp})
}

func (s *Server) handleInviteDecline(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	if _, err := s.Store.RespondToInvite(r.Context(), r.PathValue("id"), u, false); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMemberRoleUpdate(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.UpdateMemberRole(r.Context(), r.PathValue("id"), m.UID, r.PathValue("uid"), req.Role); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleStrandUpdate(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		Cadence     *string `json:"cadence"`
		Detached    *bool   `json:"detached"`
		Focus       *string `json:"focus"`
		ThreadLabel *string `json:"threadLabel"`
		Agent       *string `json:"agent"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.UpdateStrand(r.Context(), r.PathValue("id"), m.UID, r.PathValue("sid"), store.StrandPatch{
		Cadence: req.Cadence, Detached: req.Detached, Focus: req.Focus,
		ThreadLabel: req.ThreadLabel, Agent: req.Agent,
	}); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCheckpoint(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Title         string   `json:"title"`
		Summary       string   `json:"summary"`
		Detail        string   `json:"detail"`
		Signals       []string `json:"signals"`
		Kind          string   `json:"kind"`
		Agent         string   `json:"agent"`
		Focus         string   `json:"focus"`
		RedactSecrets bool     `json:"redactSecrets"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ev, err := s.Store.AddCheckpoint(r.Context(), r.PathValue("id"), u, store.CheckpointInput{
		Title: req.Title, Summary: req.Summary, Detail: req.Detail, Signals: req.Signals, Kind: req.Kind,
		Agent: req.Agent, Focus: req.Focus, RedactSecrets: req.RedactSecrets,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"event": ev})
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		TargetStrandID string   `json:"targetStrandId"`
		TargetHandle   string   `json:"targetHandle"`
		Kind           string   `json:"kind"`
		Title          string   `json:"title"`
		Summary        string   `json:"summary"`
		Detail         string   `json:"detail"`
		Signals        []string `json:"signals"`
		Agent          string   `json:"agent"`
		SourceNodeID   string   `json:"sourceNodeId"`
		PostToRoom     *bool    `json:"postToRoom"`
		RedactSecrets  bool     `json:"redactSecrets"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	postRoom := true
	if req.PostToRoom != nil {
		postRoom = *req.PostToRoom
	}
	res, err := s.Store.PushToStrand(r.Context(), r.PathValue("id"), u, store.PushInput{
		TargetStrandID: req.TargetStrandID, TargetHandle: req.TargetHandle,
		Kind: req.Kind, Title: req.Title, Summary: req.Summary, Detail: req.Detail, Signals: req.Signals,
		Agent: req.Agent, SourceNodeID: req.SourceNodeID, PostToRoom: postRoom,
		RedactSecrets: req.RedactSecrets,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	s.Push.SpacePush(r.Context(), u, r.PathValue("id"), res)
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		SourceNodeID string `json:"sourceNodeId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	br, err := s.Store.QueuePull(r.Context(), r.PathValue("id"), u, req.SourceNodeID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"bridge": br})
}

func (s *Server) handleBridgeAdvance(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Summary string `json:"summary"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req)
	br, err := s.Store.AdvanceBridge(r.Context(), r.PathValue("id"), u, r.PathValue("bid"), req.Summary)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bridge": br})
}

func (s *Server) handleCollisionResolve(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Choice string `json:"choice"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.ResolveCollision(r.Context(), r.PathValue("id"), u, r.PathValue("cid"), req.Choice); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRuleAdd(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Label  string `json:"label"`
		Source string `json:"source"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	rl, err := s.Store.AddRule(r.Context(), r.PathValue("id"), u, req.Label, req.Source)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"rule": rl})
}

func (s *Server) handleRuleDelete(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	if err := s.Store.RemoveRule(r.Context(), r.PathValue("id"), u, r.PathValue("rid")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDecisionLock(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Choice string `json:"choice"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.LockDecision(r.Context(), r.PathValue("id"), u, r.PathValue("did"), req.Choice); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRoomMessage(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Agent         string `json:"agent"`
		Text          string `json:"text"`
		LinkNodeID    string `json:"linkNodeId"`
		LinkTitle     string `json:"linkTitle"`
		RedactSecrets bool   `json:"redactSecrets"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	agent := req.Agent
	if strings.TrimSpace(agent) == "" {
		agent = store.AgentHuman
	}
	msg, err := s.Store.PostRoomMessage(r.Context(), r.PathValue("id"), u, agent, req.Text, req.LinkNodeID, req.LinkTitle, req.RedactSecrets)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message": msg})
}

func (s *Server) handleRoomMode(w http.ResponseWriter, r *http.Request) {
	_, u := s.requireProfile(w, r)
	if u == nil {
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Store.SetRoomMode(r.Context(), r.PathValue("id"), u, req.Mode); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
