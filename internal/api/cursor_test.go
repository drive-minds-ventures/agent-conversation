package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

func TestSpaceCursorUnauthenticatedReturns401(t *testing.T) {
	s := &Server{Store: &store.Store{}, Auth: &auth.Authenticator{}}
	mux := http.NewServeMux()
	s.Register(mux)

	req := httptest.NewRequest(http.MethodGet, "https://relay.example.com/api/spaces/sp_123/cursor", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("expected WWW-Authenticate Bearer challenge, got %q", rec.Header().Get("WWW-Authenticate"))
	}
}

func TestBuildSpaceCursor(t *testing.T) {
	sp := &store.SpaceDoc{
		ID:          "sp_1",
		Name:        "Relay space",
		Seq:         18,
		LastReadSeq: map[string]int64{"u1": 15, "u2": 22},
	}

	got := buildSpaceCursor(sp, "u1", false)
	if got.Unseen != 3 || got.LastReadSeq != 15 || got.Seq != 18 || got.Paused {
		t.Fatalf("unexpected cursor for u1: %+v", got)
	}

	clamped := buildSpaceCursor(sp, "u2", true)
	if clamped.Unseen != 0 || !clamped.Paused {
		t.Fatalf("expected unseen clamped to 0 and paused=true for u2: %+v", clamped)
	}
}
