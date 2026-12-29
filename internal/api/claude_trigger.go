package api

import (
	"errors"
	"net/http"

	"github.com/drive-minds-ventures/agent-conversation/internal/livepush"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

func writeLivePushErr(w http.ResponseWriter, err error) {
	var refused *livepush.FireError
	switch {
	case errors.As(err, &refused):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": refused.Message})
	case errors.Is(err, livepush.ErrHourlyCap):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": err.Error()})
	default:
		writeErr(w, err)
	}
}

func (s *Server) handleClaudeTriggerGet(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	trigger, err := s.Store.GetClaudeTrigger(r.Context(), m.UID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trigger": trigger})
}

func (s *Server) handleClaudeTriggerSave(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	var req struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	trigger, err := s.Push.Save(r.Context(), m.UID, m.Email, req.URL, req.Token)
	if err != nil {
		writeLivePushErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trigger": trigger})
}

func (s *Server) handleClaudeTriggerDelete(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	if err := s.Store.DeleteClaudeTrigger(r.Context(), m.UID); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleClaudeTriggerTest(w http.ResponseWriter, r *http.Request) {
	m := s.requireMember(w, r)
	if m == nil {
		return
	}
	sessionURL, err := s.Push.Test(r.Context(), m.UID)
	if err != nil {
		writeLivePushErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sessionUrl": sessionURL})
}
