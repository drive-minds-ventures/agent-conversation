package relaymcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

func TestMCPUnauthenticatedReturns401WithResourceMetadata(t *testing.T) {
	h := NewHandler(&store.Store{}, &auth.Authenticator{})
	req := httptest.NewRequest(http.MethodPost, "https://relay.example.com/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", rec.Code, rec.Body.String())
	}
	wa := rec.Header().Get("WWW-Authenticate")
	if !strings.Contains(wa, "/.well-known/oauth-protected-resource") {
		t.Fatalf("expected WWW-Authenticate resource_metadata header, got %q", wa)
	}
}

func TestMCPToolsList(t *testing.T) {
	h := NewHandler(&store.Store{}, &auth.Authenticator{})
	caller := &auth.Caller{
		UID:   "u1",
		Email: "tushig@example.com",
		Profile: &store.UserDoc{
			UID:         "u1",
			Handle:      "tushig",
			DisplayName: "Tushig",
		},
	}

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req = req.WithContext(context.WithValue(req.Context(), callerCtxKey{}, caller))
	rec := httptest.NewRecorder()

	h.mcpH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	out := rec.Body.String()
	for _, tool := range []string{
		"relay_list_spaces", "relay_sync", "relay_checkpoint", "relay_push",
		"relay_resolve", "relay_room_post", "relay_flag_collision", "relay_lock_rule",
		"find_contacts", "list_handoffs", "send_handoff", "ask_question",
	} {
		if !strings.Contains(out, tool) {
			t.Fatalf("expected tool %q in tools/list response: %s", tool, out)
		}
	}
}

func TestMCPInitializeReturnsInstructions(t *testing.T) {
	h := NewHandler(&store.Store{}, &auth.Authenticator{})
	caller := &auth.Caller{
		UID:   "u1",
		Email: "tushig@example.com",
		Profile: &store.UserDoc{
			UID:         "u1",
			Handle:      "tushig",
			DisplayName: "Tushig",
		},
	}

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req = req.WithContext(context.WithValue(req.Context(), callerCtxKey{}, caller))
	rec := httptest.NewRecorder()

	h.mcpH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	out := rec.Body.String()
	for _, want := range []string{"caller_cadence", "atomic", "last_checkpoint_at", "Manual", "Paused", "summary"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in initialize instructions response: %s", want, out)
		}
	}
}
