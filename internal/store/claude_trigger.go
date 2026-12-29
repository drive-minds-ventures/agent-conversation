package store

import (
	"context"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
)

// ClaudeTrigger is a user's Claude scheduled task that the relay starts when something arrives for them.
// The server has to send the token to Claude, so unlike ar_ tokens it can't be stored as a hash. It stays in a
// collection that clients can't read, and out of the JSON the owner sees.
type ClaudeTrigger struct {
	UID            string     `firestore:"uid" json:"-"`
	Email          string     `firestore:"email" json:"-"`
	RoutineID      string     `firestore:"routineId" json:"routineId"`
	Token          string     `firestore:"token" json:"-"`
	NeedsReconnect bool       `firestore:"needsReconnect" json:"needsReconnect"`
	LastError      string     `firestore:"lastError" json:"lastError"`
	LastSessionURL string     `firestore:"lastSessionUrl" json:"lastSessionUrl"`
	LastFiredAt    *time.Time `firestore:"lastFiredAt" json:"lastFiredAt"`
	HourStart      time.Time  `firestore:"hourStart" json:"-"`
	HourCount      int        `firestore:"hourCount" json:"-"`
	CreatedAt      time.Time  `firestore:"createdAt" json:"createdAt"`
}

func (s *Store) claudeTriggerRef(uid string) *firestore.DocumentRef {
	return s.DB.Collection("claude_triggers").Doc(uid)
}

func (s *Store) GetClaudeTrigger(ctx context.Context, uid string) (*ClaudeTrigger, error) {
	snap, err := s.claudeTriggerRef(uid).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var t ClaudeTrigger
	if err := snap.DataTo(&t); err != nil {
		return nil, err
	}
	return &t, nil
}

// SaveClaudeTrigger replaces any earlier trigger but keeps its hourly count, so saving again isn't a way around the cap.
func (s *Store) SaveClaudeTrigger(ctx context.Context, uid, email, routineID, token string) (*ClaudeTrigger, error) {
	t := ClaudeTrigger{
		UID: uid, Email: scrub.NormalizeEmail(email), RoutineID: routineID,
		Token: token, CreatedAt: time.Now().UTC(),
	}
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		ref := s.claudeTriggerRef(uid)
		snap, err := tx.Get(ref)
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		if err == nil {
			var old ClaudeTrigger
			if err := snap.DataTo(&old); err != nil {
				return err
			}
			t.HourStart, t.HourCount = old.HourStart, old.HourCount
		}
		return tx.Set(ref, t)
	})
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) DeleteClaudeTrigger(ctx context.Context, uid string) error {
	_, err := s.claudeTriggerRef(uid).Delete(ctx)
	return err
}

// ClaimClaudeFire counts one start against the hourly cap. claimed is false when the cap is reached or the
// trigger needs reconnecting.
func (s *Store) ClaimClaudeFire(ctx context.Context, uid string, maxPerHour int) (trigger *ClaudeTrigger, claimed bool, err error) {
	err = s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		claimed = false
		ref := s.claudeTriggerRef(uid)
		snap, err := tx.Get(ref)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return ErrNotFound
			}
			return err
		}
		var t ClaudeTrigger
		if err := snap.DataTo(&t); err != nil {
			return err
		}
		trigger = &t
		if t.NeedsReconnect {
			return nil
		}
		now := time.Now().UTC()
		if now.Sub(t.HourStart) >= time.Hour {
			t.HourStart, t.HourCount = now, 0
		}
		if t.HourCount >= maxPerHour {
			return nil
		}
		t.HourCount++
		claimed = true
		return tx.Update(ref, []firestore.Update{
			{Path: "hourStart", Value: t.HourStart},
			{Path: "hourCount", Value: t.HourCount},
		})
	})
	return trigger, claimed, err
}

// RecordClaudeFire saves how a start went, unless the owner replaced or removed the trigger meanwhile.
func (s *Store) RecordClaudeFire(ctx context.Context, fired *ClaudeTrigger, sessionURL, lastError string, needsReconnect bool) error {
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		ref := s.claudeTriggerRef(fired.UID)
		snap, err := tx.Get(ref)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return nil
			}
			return err
		}
		var current ClaudeTrigger
		if err := snap.DataTo(&current); err != nil {
			return err
		}
		if current.Token != fired.Token {
			return nil
		}
		updates := []firestore.Update{
			{Path: "lastError", Value: lastError},
			{Path: "needsReconnect", Value: needsReconnect},
		}
		if lastError == "" {
			updates = append(updates,
				firestore.Update{Path: "lastFiredAt", Value: firestore.ServerTimestamp},
				firestore.Update{Path: "lastSessionUrl", Value: sessionURL})
		}
		return tx.Update(ref, updates)
	})
}

// StrandPaused reports whether a member paused or detached their agent in a space.
func (s *Store) StrandPaused(ctx context.Context, spaceID, strandID string) (bool, error) {
	snap, err := s.DB.Collection("spaces").Doc(spaceID).Collection("strands").Doc(strandID).Get(ctx)
	if err != nil {
		return false, err
	}
	var st StrandDoc
	if err := snap.DataTo(&st); err != nil {
		return false, err
	}
	return st.Detached || st.Cadence == CadencePaused, nil
}
