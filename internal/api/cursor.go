package api

import (
	"net/http"

	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

type spaceCursorResponse struct {
	SpaceID     string `json:"space_id"`
	Name        string `json:"name"`
	Seq         int64  `json:"seq"`
	LastReadSeq int64  `json:"last_read_seq"`
	Unseen      int64  `json:"unseen"`
	Paused      bool   `json:"paused"`
}

func buildSpaceCursor(sp *store.SpaceDoc, uid string, paused bool) spaceCursorResponse {
	lastRead := sp.LastReadSeq[uid]
	unseen := sp.Seq - lastRead
	if unseen < 0 {
		unseen = 0
	}
	return spaceCursorResponse{
		SpaceID:     sp.ID,
		Name:        sp.Name,
		Seq:         sp.Seq,
		LastReadSeq: lastRead,
		Unseen:      unseen,
		Paused:      paused,
	}
}

// handleSpaceCursor returns only sequence/pause metadata for lightweight polling watchers.
// Accepts OAuth aro_, personal ar_, or Firebase ID tokens via AuthenticateMCPCaller.
func (s *Server) handleSpaceCursor(w http.ResponseWriter, r *http.Request) {
	caller, err := s.Auth.AuthenticateMCPCaller(r.Context(), r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if caller == nil {
		auth.WriteMCPUnauthorized(w, r)
		return
	}
	sp, err := s.Store.ResolveSpaceForCaller(r.Context(), caller.UID, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	paused, _ := s.Store.StrandPaused(r.Context(), sp.ID, "st_"+caller.UID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, buildSpaceCursor(sp, caller.UID, paused))
}
