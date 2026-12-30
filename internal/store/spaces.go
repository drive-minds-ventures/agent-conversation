package store

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
)

func (s *Store) canWriteSpace(sp *SpaceDoc, uid string) bool {
	if sp == nil {
		return false
	}
	m, ok := sp.Members[uid]
	if !ok {
		return false
	}
	return m.Role != RoleReadOnly
}

func containsStr(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func (s *Store) GetSpace(ctx context.Context, spaceID, uid string) (*SpaceDoc, error) {
	id := strings.TrimSpace(spaceID)
	if id == "" {
		return nil, ErrNotFound
	}
	snap, err := s.DB.Collection("spaces").Doc(id).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var sp SpaceDoc
	if err := snap.DataTo(&sp); err != nil {
		return nil, err
	}
	sp.ID = snap.Ref.ID
	if !containsStr(sp.MemberUIDs, uid) {
		return nil, ErrForbidden
	}
	normalizeSpace(&sp)
	return &sp, nil
}

func normalizeSpace(sp *SpaceDoc) {
	if sp.Members == nil {
		sp.Members = map[string]SpaceMember{}
	}
	if sp.Rules == nil {
		sp.Rules = []SpaceRule{}
	}
	if sp.OpenDecisions == nil {
		sp.OpenDecisions = []OpenDecision{}
	}
	if sp.LastReadSeq == nil {
		sp.LastReadSeq = map[string]int64{}
	}
	if sp.RoomMode == "" {
		sp.RoomMode = RoomObserve
	}
}

func (s *Store) ListUserSpaces(ctx context.Context, uid string) ([]SpaceDoc, error) {
	iter := s.DB.Collection("spaces").Where("memberUids", "array-contains", uid).Limit(100).Documents(ctx)
	defer iter.Stop()
	var out []SpaceDoc
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var sp SpaceDoc
		if err := doc.DataTo(&sp); err != nil {
			log.Printf("store: decode spaces/%s: %v", doc.Ref.ID, err)
			continue
		}
		sp.ID = doc.Ref.ID
		normalizeSpace(&sp)
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (s *Store) ResolveSpaceForCaller(ctx context.Context, uid, query string) (*SpaceDoc, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("%w: space_id or space name is required", ErrBadInput)
	}
	if sp, err := s.GetSpace(ctx, q, uid); err == nil {
		return sp, nil
	}
	spaces, err := s.ListUserSpaces(ctx, uid)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(q)
	normH := scrub.NormalizeHandle(q)
	for i := range spaces {
		if strings.ToLower(spaces[i].Name) == lower {
			return &spaces[i], nil
		}
	}
	for i := range spaces {
		if spaces[i].Kind == SpaceDirect && normH != "" {
			for mUID, m := range spaces[i].Members {
				if mUID != uid && m.Handle == normH {
					return &spaces[i], nil
				}
			}
		}
	}
	var partial []SpaceDoc
	for _, sp := range spaces {
		if strings.Contains(strings.ToLower(sp.Name), lower) {
			partial = append(partial, sp)
		}
	}
	if len(partial) == 1 {
		return &partial[0], nil
	}
	if len(partial) > 1 {
		return nil, fmt.Errorf("%w: multiple spaces matched '%s'; pass an exact space_id", ErrConflict, q)
	}
	return nil, fmt.Errorf("%w: space '%s' not found", ErrNotFound, q)
}

func (s *Store) ListStrands(ctx context.Context, spaceID string) ([]StrandDoc, error) {
	iter := s.DB.Collection("spaces").Doc(spaceID).Collection("strands").Limit(50).Documents(ctx)
	defer iter.Stop()
	var out []StrandDoc
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var st StrandDoc
		if err := doc.DataTo(&st); err != nil {
			log.Printf("store: decode spaces/%s/strands/%s: %v", spaceID, doc.Ref.ID, err)
			continue
		}
		st.ID = doc.Ref.ID
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Handle < out[j].Handle
	})
	return out, nil
}

func (s *Store) CreateSpace(ctx context.Context, owner *UserDoc, kind, rawName, inviteHandle string) (*SpaceDoc, *InviteDoc, error) {
	if kind != SpaceDirect {
		kind = SpaceGroup
	}
	ownerAgent := NormalizeAgent(owner.ActiveAgent)
	var peer *UserDoc
	if strings.TrimSpace(inviteHandle) != "" {
		u, err := s.ResolveRecipient(ctx, inviteHandle)
		if err != nil {
			return nil, nil, err
		}
		if u.UID == owner.UID {
			return nil, nil, fmt.Errorf("%w: cannot invite yourself", ErrBadInput)
		}
		peer = u
	}

	// Reuse existing 1:1 Direct space between the same two users if one already exists.
	if kind == SpaceDirect && peer != nil {
		existing, err := s.ListUserSpaces(ctx, owner.UID)
		if err != nil {
			return nil, nil, err
		}
		for i := range existing {
			if existing[i].Kind == SpaceDirect && len(existing[i].MemberUIDs) == 2 && containsStr(existing[i].MemberUIDs, peer.UID) {
				return &existing[i], nil, nil
			}
		}
	}

	name := scrub.Truncate(rawName, 120)
	if name == "" {
		if kind == SpaceDirect && peer != nil {
			name = "@" + peer.Handle
		} else {
			return nil, nil, fmt.Errorf("%w: space name is required", ErrBadInput)
		}
	}

	spaceID := scrub.MakeID("sp")
	inviteCode := scrub.RandomHex(6)
	now := time.Now().UTC()

	memberUIDs := []string{owner.UID}
	members := map[string]SpaceMember{
		owner.UID: {
			UID:         owner.UID,
			Handle:      owner.Handle,
			DisplayName: owner.DisplayName,
			Role:        RoleOwner,
			Agent:       ownerAgent,
		},
	}

	batch := s.DB.Batch()
	spRef := s.DB.Collection("spaces").Doc(spaceID)

	ownerStrandID := "st_" + owner.UID
	ownerStrand := map[string]any{
		"id":          ownerStrandID,
		"uid":         owner.UID,
		"handle":      owner.Handle,
		"person":      owner.DisplayName,
		"agent":       ownerAgent,
		"lastSeenAt":  firestore.ServerTimestamp,
		"focus":       "Waiting for first session",
		"threadLabel": "Not linked yet",
		"cadence":     CadenceAuto,
		"detached":    false,
		"cursorSeq":   int64(0),
		"order":       0,
		"updatedAt":   firestore.ServerTimestamp,
	}
	batch.Set(spRef.Collection("strands").Doc(ownerStrandID), ownerStrand)

	var createdInvite *InviteDoc
	if kind == SpaceDirect && peer != nil {
		peerAgent := NormalizeAgent(peer.ActiveAgent)
		memberUIDs = append(memberUIDs, peer.UID)
		members[peer.UID] = SpaceMember{
			UID:         peer.UID,
			Handle:      peer.Handle,
			DisplayName: peer.DisplayName,
			Role:        RoleMember,
			Agent:       peerAgent,
		}
		peerStrandID := "st_" + peer.UID
		batch.Set(spRef.Collection("strands").Doc(peerStrandID), map[string]any{
			"id":          peerStrandID,
			"uid":         peer.UID,
			"handle":      peer.Handle,
			"person":      peer.DisplayName,
			"agent":       peerAgent,
			"lastSeenAt":  peer.LastSeenAt,
			"focus":       "Not linked yet",
			"threadLabel": "Pending",
			"cadence":     CadenceAuto,
			"detached":    false,
			"cursorSeq":   int64(0),
			"order":       1,
			"updatedAt":   firestore.ServerTimestamp,
		})
	} else if peer != nil {
		invID := scrub.MakeID("inv")
		createdInvite = &InviteDoc{
			ID:         invID,
			SpaceID:    spaceID,
			SpaceName:  name,
			FromUID:    owner.UID,
			FromHandle: owner.Handle,
			FromAgent:  ownerAgent,
			ToUID:      peer.UID,
			ToHandle:   peer.Handle,
			Status:     "pending",
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		batch.Set(s.DB.Collection("invites").Doc(invID), map[string]any{
			"id":         invID,
			"spaceId":    spaceID,
			"spaceName":  name,
			"fromUid":    owner.UID,
			"fromHandle": owner.Handle,
			"fromAgent":  ownerAgent,
			"toUid":      peer.UID,
			"toHandle":   peer.Handle,
			"status":     "pending",
			"createdAt":  firestore.ServerTimestamp,
			"updatedAt":  firestore.ServerTimestamp,
		})
	}

	batch.Set(spRef, map[string]any{
		"id":            spaceID,
		"kind":          kind,
		"name":          name,
		"ownerUid":      owner.UID,
		"memberUids":    memberUIDs,
		"members":       members,
		"rules":         []SpaceRule{},
		"openDecisions": []OpenDecision{},
		"roomMode":      RoomObserve,
		"inviteCode":    inviteCode,
		"seq":           int64(0),
		"lastReadSeq":   map[string]int64{owner.UID: 0},
		"createdAt":     firestore.ServerTimestamp,
		"updatedAt":     firestore.ServerTimestamp,
	})

	if _, err := batch.Commit(ctx); err != nil {
		return nil, nil, err
	}

	sp := &SpaceDoc{
		ID:            spaceID,
		Kind:          kind,
		Name:          name,
		OwnerUID:      owner.UID,
		MemberUIDs:    memberUIDs,
		Members:       members,
		Rules:         []SpaceRule{},
		OpenDecisions: []OpenDecision{},
		RoomMode:      RoomObserve,
		InviteCode:    inviteCode,
		Seq:           0,
		LastReadSeq:   map[string]int64{owner.UID: 0},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	return sp, createdInvite, nil
}

func (s *Store) InviteToSpace(ctx context.Context, spaceID string, caller *UserDoc, targetHandle string) (*InviteDoc, error) {
	sp, err := s.GetSpace(ctx, spaceID, caller.UID)
	if err != nil {
		return nil, err
	}
	if !s.canWriteSpace(sp, caller.UID) {
		return nil, fmt.Errorf("%w: read-only members cannot send invites", ErrForbidden)
	}
	target, err := s.ResolveRecipient(ctx, targetHandle)
	if err != nil {
		return nil, err
	}
	if containsStr(sp.MemberUIDs, target.UID) {
		return nil, fmt.Errorf("%w: @%s is already in this space", ErrConflict, target.Handle)
	}
	invID := scrub.MakeID("inv")
	now := time.Now().UTC()
	inv := &InviteDoc{
		ID:         invID,
		SpaceID:    sp.ID,
		SpaceName:  sp.Name,
		FromUID:    caller.UID,
		FromHandle: caller.Handle,
		FromAgent:  NormalizeAgent(caller.ActiveAgent),
		ToUID:      target.UID,
		ToHandle:   target.Handle,
		Status:     "pending",
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	_, err = s.DB.Collection("invites").Doc(invID).Set(ctx, map[string]any{
		"id":         invID,
		"spaceId":    sp.ID,
		"spaceName":  sp.Name,
		"fromUid":    caller.UID,
		"fromHandle": caller.Handle,
		"fromAgent":  inv.FromAgent,
		"toUid":      target.UID,
		"toHandle":   target.Handle,
		"status":     "pending",
		"createdAt":  firestore.ServerTimestamp,
		"updatedAt":  firestore.ServerTimestamp,
	})
	return inv, err
}

func (s *Store) RespondToInvite(ctx context.Context, inviteID string, caller *UserDoc, accept bool) (*SpaceDoc, error) {
	var joined *SpaceDoc
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		invRef := s.DB.Collection("invites").Doc(inviteID)
		invSnap, err := tx.Get(invRef)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return ErrNotFound
			}
			return err
		}
		var inv InviteDoc
		if err := invSnap.DataTo(&inv); err != nil {
			return err
		}
		if inv.ToUID != caller.UID {
			return ErrForbidden
		}
		if inv.Status != "pending" {
			return fmt.Errorf("%w: invite already %s", ErrConflict, inv.Status)
		}
		newStatus := "declined"
		if accept {
			newStatus = "accepted"
			spRef := s.DB.Collection("spaces").Doc(inv.SpaceID)
			spSnap, err := tx.Get(spRef)
			if err != nil {
				return ErrNotFound
			}
			var sp SpaceDoc
			if err := spSnap.DataTo(&sp); err != nil {
				return err
			}
			normalizeSpace(&sp)
			if !containsStr(sp.MemberUIDs, caller.UID) {
				if len(sp.MemberUIDs) >= 25 {
					return fmt.Errorf("%w: space is full (max 25 members)", ErrBadInput)
				}
				agent := NormalizeAgent(caller.ActiveAgent)
				sp.MemberUIDs = append(sp.MemberUIDs, caller.UID)
				sp.Members[caller.UID] = SpaceMember{
					UID:         caller.UID,
					Handle:      caller.Handle,
					DisplayName: caller.DisplayName,
					Role:        RoleMember,
					Agent:       agent,
				}
				strandID := "st_" + caller.UID
				if err := tx.Set(spRef.Collection("strands").Doc(strandID), map[string]any{
					"id":          strandID,
					"uid":         caller.UID,
					"handle":      caller.Handle,
					"person":      caller.DisplayName,
					"agent":       agent,
					"lastSeenAt":  firestore.ServerTimestamp,
					"focus":       "Not linked yet",
					"threadLabel": "Not linked yet",
					"cadence":     CadenceAuto,
					"detached":    false,
					"cursorSeq":   sp.Seq,
					"order":       len(sp.MemberUIDs) - 1,
					"updatedAt":   firestore.ServerTimestamp,
				}); err != nil {
					return err
				}
				sp.LastReadSeq[caller.UID] = sp.Seq
				if err := tx.Update(spRef, []firestore.Update{
					{Path: "memberUids", Value: sp.MemberUIDs},
					{Path: "members", Value: sp.Members},
					{Path: "lastReadSeq", Value: sp.LastReadSeq},
					{Path: "updatedAt", Value: firestore.ServerTimestamp},
				}); err != nil {
					return err
				}
			}
			sp.ID = spRef.ID
			joined = &sp
		}
		return tx.Update(invRef, []firestore.Update{
			{Path: "status", Value: newStatus},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
	return joined, err
}

func (s *Store) JoinSpaceByCode(ctx context.Context, code string, caller *UserDoc) (*SpaceDoc, error) {
	c := strings.TrimSpace(code)
	if c == "" {
		return nil, ErrNotFound
	}
	iter := s.DB.Collection("spaces").Where("inviteCode", "==", c).Limit(1).Documents(ctx)
	defer iter.Stop()
	doc, err := iter.Next()
	if err == iterator.Done {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	spaceID := doc.Ref.ID
	var joined *SpaceDoc
	err = s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return err
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		sp.ID = spRef.ID
		normalizeSpace(&sp)
		if containsStr(sp.MemberUIDs, caller.UID) {
			joined = &sp
			return nil
		}
		if len(sp.MemberUIDs) >= 25 {
			return fmt.Errorf("%w: space is full", ErrBadInput)
		}
		agent := NormalizeAgent(caller.ActiveAgent)
		sp.MemberUIDs = append(sp.MemberUIDs, caller.UID)
		sp.Members[caller.UID] = SpaceMember{
			UID:         caller.UID,
			Handle:      caller.Handle,
			DisplayName: caller.DisplayName,
			Role:        RoleMember,
			Agent:       agent,
		}
		sp.LastReadSeq[caller.UID] = sp.Seq
		strandID := "st_" + caller.UID
		if err := tx.Set(spRef.Collection("strands").Doc(strandID), map[string]any{
			"id":          strandID,
			"uid":         caller.UID,
			"handle":      caller.Handle,
			"person":      caller.DisplayName,
			"agent":       agent,
			"lastSeenAt":  firestore.ServerTimestamp,
			"focus":       "Joined via invite link",
			"threadLabel": "Not linked yet",
			"cadence":     CadenceAuto,
			"detached":    false,
			"cursorSeq":   sp.Seq,
			"order":       len(sp.MemberUIDs) - 1,
			"updatedAt":   firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		if err := tx.Update(spRef, []firestore.Update{
			{Path: "memberUids", Value: sp.MemberUIDs},
			{Path: "members", Value: sp.Members},
			{Path: "lastReadSeq", Value: sp.LastReadSeq},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		joined = &sp
		return nil
	})
	return joined, err
}

func (s *Store) UpdateMemberRole(ctx context.Context, spaceID, ownerUID, targetUID, role string) error {
	if role != RoleMember && role != RoleReadOnly {
		return fmt.Errorf("%w: invalid role", ErrBadInput)
	}
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		snap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := snap.DataTo(&sp); err != nil {
			return err
		}
		if sp.OwnerUID != ownerUID {
			return fmt.Errorf("%w: only the space owner can change roles", ErrForbidden)
		}
		if targetUID == sp.OwnerUID {
			return fmt.Errorf("%w: cannot change the owner role", ErrBadInput)
		}
		m, ok := sp.Members[targetUID]
		if !ok {
			return ErrNotFound
		}
		m.Role = role
		sp.Members[targetUID] = m
		return tx.Update(spRef, []firestore.Update{
			{Path: "members", Value: sp.Members},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
}

type StrandPatch struct {
	Cadence     *string
	Detached    *bool
	Focus       *string
	ThreadLabel *string
	Agent       *string
}

func (s *Store) UpdateStrand(ctx context.Context, spaceID, callerUID, strandID string, patch StrandPatch) error {
	sp, err := s.GetSpace(ctx, spaceID, callerUID)
	if err != nil {
		return err
	}
	stRef := s.DB.Collection("spaces").Doc(sp.ID).Collection("strands").Doc(strandID)
	snap, err := stRef.Get(ctx)
	if err != nil {
		return ErrNotFound
	}
	var st StrandDoc
	if err := snap.DataTo(&st); err != nil {
		return err
	}
	if st.UID != callerUID && sp.OwnerUID != callerUID {
		return ErrForbidden
	}
	updates := []firestore.Update{{Path: "updatedAt", Value: firestore.ServerTimestamp}}
	if patch.Cadence != nil {
		c := *patch.Cadence
		if c != CadenceAuto && c != CadenceManual && c != CadencePaused {
			return fmt.Errorf("%w: invalid cadence", ErrBadInput)
		}
		updates = append(updates, firestore.Update{Path: "cadence", Value: c})
	}
	if patch.Detached != nil {
		updates = append(updates, firestore.Update{Path: "detached", Value: *patch.Detached})
	}
	if patch.Focus != nil {
		updates = append(updates, firestore.Update{Path: "focus", Value: scrub.Truncate(*patch.Focus, 240)})
	}
	if patch.ThreadLabel != nil {
		updates = append(updates, firestore.Update{Path: "threadLabel", Value: scrub.Truncate(*patch.ThreadLabel, 160)})
	}
	if patch.Agent != nil {
		updates = append(updates, firestore.Update{Path: "agent", Value: NormalizeAgent(*patch.Agent)})
	}
	_, err = stRef.Update(ctx, updates)
	return err
}

func (s *Store) MarkSpaceRead(ctx context.Context, spaceID, uid string) error {
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		snap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := snap.DataTo(&sp); err != nil {
			return err
		}
		if !containsStr(sp.MemberUIDs, uid) {
			return ErrForbidden
		}
		normalizeSpace(&sp)
		sp.LastReadSeq[uid] = sp.Seq
		return tx.Update(spRef, []firestore.Update{
			{Path: "lastReadSeq", Value: sp.LastReadSeq},
		})
	})
}

type SyncRequest struct {
	Agent       string
	Focus       string
	ThreadLabel string
	SinceCursor int64
}

type SyncResult struct {
	Space               *SpaceDoc    `json:"space"`
	Strands             []StrandDoc  `json:"strands"`
	Events              []EventDoc   `json:"events"`
	Messages            []MessageDoc `json:"messages"`
	PulledBridges       []string     `json:"pulled_bridges"`
	Cursor              int64        `json:"cursor"`
	CallerCadence       string       `json:"caller_cadence"`
	CallerDetached      bool         `json:"caller_detached"`
	LastCheckpointAt    *time.Time   `json:"last_checkpoint_at,omitempty"`
	LastCheckpointTitle string       `json:"last_checkpoint_title,omitempty"`
}

func (s *Store) SyncStrand(ctx context.Context, spaceID string, caller *UserDoc, req SyncRequest) (*SyncResult, error) {
	sp, err := s.GetSpace(ctx, spaceID, caller.UID)
	if err != nil {
		return nil, err
	}
	agent := NormalizeAgent(req.Agent)
	if req.Agent == "" {
		if m, ok := sp.Members[caller.UID]; ok && m.Agent != "" {
			agent = m.Agent
		}
	}
	strandID := "st_" + caller.UID
	stRef := s.DB.Collection("spaces").Doc(sp.ID).Collection("strands").Doc(strandID)
	stUpdates := []firestore.Update{
		{Path: "agent", Value: agent},
		{Path: "lastSeenAt", Value: firestore.ServerTimestamp},
		{Path: "cursorSeq", Value: sp.Seq},
		{Path: "updatedAt", Value: firestore.ServerTimestamp},
	}
	if strings.TrimSpace(req.Focus) != "" {
		stUpdates = append(stUpdates, firestore.Update{Path: "focus", Value: scrub.Truncate(req.Focus, 240)})
	}
	if strings.TrimSpace(req.ThreadLabel) != "" {
		stUpdates = append(stUpdates, firestore.Update{Path: "threadLabel", Value: scrub.Truncate(req.ThreadLabel, 160)})
	}
	if _, err := stRef.Update(ctx, stUpdates); err != nil {
		if status.Code(err) == codes.NotFound {
			_, _ = stRef.Set(ctx, map[string]any{
				"id":          strandID,
				"uid":         caller.UID,
				"handle":      caller.Handle,
				"person":      caller.DisplayName,
				"agent":       agent,
				"lastSeenAt":  firestore.ServerTimestamp,
				"focus":       scrub.Truncate(req.Focus, 240),
				"threadLabel": scrub.Truncate(req.ThreadLabel, 160),
				"cadence":     CadenceAuto,
				"detached":    false,
				"cursorSeq":   sp.Seq,
				"order":       0,
				"updatedAt":   firestore.ServerTimestamp,
			})
		} else {
			return nil, err
		}
	}
	// Also keep global user presence fresh
	_ = s.RegisterSession(ctx, caller.UID, AgentDisplayName(agent), req.Focus)

	// Fetch newest 200 events (so active spaces >200 never stall), advance queued incoming bridges,
	// capture the caller's latest checkpoint, and return unseen events in ascending seq order.
	evCol := s.DB.Collection("spaces").Doc(sp.ID).Collection("events")
	evIter := evCol.OrderBy("seq", firestore.Desc).Limit(200).Documents(ctx)
	defer evIter.Stop()
	var events []EventDoc
	var pulled []string
	var lastCheckpointAt *time.Time
	var lastCheckpointTitle string
	batch := s.DB.Batch()
	for {
		doc, err := evIter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var ev EventDoc
		if err := doc.DataTo(&ev); err != nil {
			log.Printf("store: decode spaces/%s/events/%s: %v", sp.ID, doc.Ref.ID, err)
			continue
		}
		ev.ID = doc.Ref.ID
		if lastCheckpointAt == nil && ev.Type == "node" && ev.StrandID == strandID {
			t := ev.CreatedAt
			lastCheckpointAt = &t
			lastCheckpointTitle = ev.Title
		}
		if ev.Type == "bridge" && ev.ToStrandID == strandID && ev.Receipt == ReceiptQueued {
			batch.Update(doc.Ref, []firestore.Update{
				{Path: "receipt", Value: ReceiptPulled},
				{Path: "updatedAt", Value: firestore.ServerTimestamp},
			})
			ev.Receipt = ReceiptPulled
			pulled = append(pulled, ev.ID)
		}
		if ev.Seq > req.SinceCursor {
			events = append(events, ev)
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	if len(pulled) > 0 {
		if _, err := batch.Commit(ctx); err != nil {
			return nil, err
		}
	}

	msgIter := s.DB.Collection("spaces").Doc(sp.ID).Collection("messages").OrderBy("createdAt", firestore.Desc).Limit(40).Documents(ctx)
	defer msgIter.Stop()
	var msgs []MessageDoc
	for {
		doc, err := msgIter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var m MessageDoc
		if err := doc.DataTo(&m); err != nil {
			log.Printf("store: decode spaces/%s/messages/%s: %v", sp.ID, doc.Ref.ID, err)
			continue
		}
		m.ID = doc.Ref.ID
		msgs = append(msgs, m)
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].CreatedAt.Before(msgs[j].CreatedAt) })

	strands, _ := s.ListStrands(ctx, sp.ID)
	callerCadence := CadenceAuto
	callerDetached := false
	for _, st := range strands {
		if st.ID == strandID {
			if st.Cadence != "" {
				callerCadence = st.Cadence
			}
			callerDetached = st.Detached
			break
		}
	}
	_ = s.MarkSpaceRead(ctx, sp.ID, caller.UID)

	return &SyncResult{
		Space:               sp,
		Strands:             strands,
		Events:              events,
		Messages:            msgs,
		PulledBridges:       pulled,
		Cursor:              sp.Seq,
		CallerCadence:       callerCadence,
		CallerDetached:      callerDetached,
		LastCheckpointAt:    lastCheckpointAt,
		LastCheckpointTitle: lastCheckpointTitle,
	}, nil
}

type CheckpointInput struct {
	Title         string
	Summary       string
	Detail        string
	Signals       []string
	Kind          string // node | bug
	Agent         string
	Focus         string
	RedactSecrets bool
}

func (s *Store) AddCheckpoint(ctx context.Context, spaceID string, caller *UserDoc, in CheckpointInput) (*EventDoc, error) {
	scalars, lists, _, err := scrub.ScanOrRedact(
		map[string]string{
			"title":   scrub.Truncate(in.Title, 200),
			"summary": scrub.Truncate(in.Summary, 160),
			"detail":  scrub.Truncate(in.Detail, 4000),
		},
		map[string][]string{
			"signals": CleanStringList(in.Signals, 16, 160),
		},
		in.RedactSecrets,
	)
	if err != nil {
		return nil, err
	}
	if scalars["title"] == "" {
		return nil, fmt.Errorf("%w: title is required", ErrBadInput)
	}
	kind := in.Kind
	if kind != "bug" {
		kind = "node"
	}

	var created *EventDoc
	err = s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		strandID := "st_" + caller.UID
		stRef := spRef.Collection("strands").Doc(strandID)
		_, stErr := tx.Get(stRef)
		strandMissing := stErr != nil && status.Code(stErr) == codes.NotFound
		if stErr != nil && !strandMissing {
			return stErr
		}

		newSeq := sp.Seq + 1
		evID := scrub.MakeID("n")
		now := time.Now().UTC()

		evDoc := map[string]any{
			"id":        evID,
			"seq":       newSeq,
			"type":      "node",
			"strandId":  strandID,
			"authorUid": caller.UID,
			"kind":      kind,
			"title":     scalars["title"],
			"detail":    scalars["detail"],
			"signals":   lists["signals"],
			"createdAt": firestore.ServerTimestamp,
			"updatedAt": firestore.ServerTimestamp,
		}
		if scalars["summary"] != "" {
			evDoc["summary"] = scalars["summary"]
		}
		if err := tx.Set(spRef.Collection("events").Doc(evID), evDoc); err != nil {
			return err
		}

		agent := sp.Members[caller.UID].Agent
		if in.Agent != "" {
			agent = NormalizeAgent(in.Agent)
			m := sp.Members[caller.UID]
			m.Agent = agent
			sp.Members[caller.UID] = m
		}
		focus := scalars["title"]
		if strings.TrimSpace(in.Focus) != "" {
			focus = scrub.Truncate(in.Focus, 240)
		}
		if strandMissing {
			if err := tx.Set(stRef, map[string]any{
				"id":          strandID,
				"uid":         caller.UID,
				"handle":      caller.Handle,
				"person":      caller.DisplayName,
				"agent":       agent,
				"lastSeenAt":  firestore.ServerTimestamp,
				"focus":       focus,
				"threadLabel": "Active session",
				"cadence":     CadenceAuto,
				"detached":    false,
				"cursorSeq":   newSeq,
				"order":       0,
				"updatedAt":   firestore.ServerTimestamp,
			}); err != nil {
				return err
			}
		} else {
			if err := tx.Update(stRef, []firestore.Update{
				{Path: "agent", Value: agent},
				{Path: "lastSeenAt", Value: firestore.ServerTimestamp},
				{Path: "focus", Value: focus},
				{Path: "cursorSeq", Value: newSeq},
				{Path: "updatedAt", Value: firestore.ServerTimestamp},
			}); err != nil {
				return err
			}
		}
		normalizeSpace(&sp)
		sp.LastReadSeq[caller.UID] = newSeq
		if err := tx.Update(spRef, []firestore.Update{
			{Path: "seq", Value: newSeq},
			{Path: "members", Value: sp.Members},
			{Path: "lastReadSeq", Value: sp.LastReadSeq},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}

		created = &EventDoc{
			ID: evID, Seq: newSeq, Type: "node", StrandID: strandID, AuthorUID: caller.UID,
			Kind: kind, Title: scalars["title"], Summary: scalars["summary"], Detail: scalars["detail"], Signals: lists["signals"],
			CreatedAt: now, UpdatedAt: now,
		}
		return nil
	})
	return created, err
}

type PushInput struct {
	TargetStrandID string
	TargetHandle   string
	Kind           string // bug | handoff | note
	Title          string
	Summary        string
	Detail         string
	Signals        []string
	Agent          string
	SourceNodeID   string
	PostToRoom     bool
	RedactSecrets  bool
}

type PushResult struct {
	Node    *EventDoc   `json:"node"`
	Bridge  *EventDoc   `json:"bridge"`
	Message *MessageDoc `json:"message,omitempty"`
}

func (s *Store) PushToStrand(ctx context.Context, spaceID string, caller *UserDoc, in PushInput) (*PushResult, error) {
	scalars, lists, _, err := scrub.ScanOrRedact(
		map[string]string{
			"title":   scrub.Truncate(in.Title, 200),
			"summary": scrub.Truncate(in.Summary, 160),
			"detail":  scrub.Truncate(in.Detail, 4000),
		},
		map[string][]string{
			"signals": CleanStringList(in.Signals, 16, 160),
		},
		in.RedactSecrets,
	)
	if err != nil {
		return nil, err
	}
	if scalars["detail"] == "" && scalars["title"] == "" {
		return nil, fmt.Errorf("%w: message is required", ErrBadInput)
	}
	kind := in.Kind
	if kind != "bug" && kind != "handoff" {
		kind = "note"
	}

	strands, err := s.ListStrands(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	var target *StrandDoc
	normTarget := scrub.NormalizeHandle(in.TargetHandle)
	for i := range strands {
		if in.TargetStrandID != "" && strands[i].ID == in.TargetStrandID {
			target = &strands[i]
			break
		}
		if normTarget != "" && strands[i].Handle == normTarget {
			target = &strands[i]
			break
		}
	}
	if target == nil {
		for i := range strands {
			if strands[i].UID != caller.UID {
				target = &strands[i]
				break
			}
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: target member strand not found in this space", ErrNotFound)
	}

	title := scalars["title"]
	if title == "" {
		switch kind {
		case "bug":
			title = "Bug for " + target.Person
		case "handoff":
			title = "Handoff for " + target.Person
		default:
			title = "Note for " + target.Person
		}
	}
	detail := scalars["detail"]
	if detail == "" {
		detail = title
	}
	sigs := lists["signals"]
	if len(sigs) == 0 {
		sigs = []string{"target = @" + target.Handle}
	}
	bridgeLabel := "Pushed " + kind

	var res PushResult
	err = s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		fromStrandID := "st_" + caller.UID
		nodeSeq := sp.Seq + 1
		brSeq := sp.Seq + 2
		nodeID := scrub.MakeID("n")
		brID := scrub.MakeID("b")
		now := time.Now().UTC()

		evKind := "node"
		if kind == "bug" {
			evKind = "bug"
		}
		brKind := kind
		if brKind == "handoff" {
			brKind = "pull"
		}

		nodeDoc := map[string]any{
			"id":        nodeID,
			"seq":       nodeSeq,
			"type":      "node",
			"strandId":  fromStrandID,
			"authorUid": caller.UID,
			"kind":      evKind,
			"title":     title,
			"detail":    detail,
			"signals":   sigs,
			"createdAt": firestore.ServerTimestamp,
			"updatedAt": firestore.ServerTimestamp,
		}
		if scalars["summary"] != "" {
			nodeDoc["summary"] = scalars["summary"]
		}
		if err := tx.Set(spRef.Collection("events").Doc(nodeID), nodeDoc); err != nil {
			return err
		}
		if err := tx.Set(spRef.Collection("events").Doc(brID), map[string]any{
			"id":           brID,
			"seq":          brSeq,
			"type":         "bridge",
			"fromStrandId": fromStrandID,
			"toStrandId":   target.ID,
			"kind":         brKind,
			"label":        bridgeLabel,
			"receipt":      ReceiptQueued,
			"sourceNodeId": nodeID,
			"createdAt":    firestore.ServerTimestamp,
			"updatedAt":    firestore.ServerTimestamp,
		}); err != nil {
			return err
		}

		agent := sp.Members[caller.UID].Agent
		if in.Agent != "" {
			agent = NormalizeAgent(in.Agent)
		}
		if in.PostToRoom && sp.RoomMode != RoomPause {
			msgID := scrub.MakeID("m")
			if err := tx.Set(spRef.Collection("messages").Doc(msgID), map[string]any{
				"id":         msgID,
				"senderUid":  caller.UID,
				"agent":      agent,
				"who":        AgentDisplayName(agent),
				"text":       detail,
				"linkNodeId": nodeID,
				"linkTitle":  title,
				"createdAt":  firestore.ServerTimestamp,
			}); err != nil {
				return err
			}
			res.Message = &MessageDoc{
				ID: msgID, SenderUID: caller.UID, Agent: agent, Who: AgentDisplayName(agent),
				Text: detail, LinkNodeID: nodeID, LinkTitle: title, CreatedAt: now,
			}
		}

		normalizeSpace(&sp)
		sp.LastReadSeq[caller.UID] = brSeq
		if err := tx.Update(spRef, []firestore.Update{
			{Path: "seq", Value: brSeq},
			{Path: "lastReadSeq", Value: sp.LastReadSeq},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		res.Node = &EventDoc{
			ID: nodeID, Seq: nodeSeq, Type: "node", StrandID: fromStrandID, AuthorUID: caller.UID,
			Kind: evKind, Title: title, Summary: scalars["summary"], Detail: detail, Signals: sigs, CreatedAt: now, UpdatedAt: now,
		}
		res.Bridge = &EventDoc{
			ID: brID, Seq: brSeq, Type: "bridge", FromStrandID: fromStrandID, ToStrandID: target.ID,
			Kind: brKind, Label: bridgeLabel, Receipt: ReceiptQueued, SourceNodeID: nodeID, CreatedAt: now, UpdatedAt: now,
		}
		return nil
	})
	return &res, err
}

func (s *Store) QueuePull(ctx context.Context, spaceID string, caller *UserDoc, sourceNodeID string) (*EventDoc, error) {
	var br *EventDoc
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		ndSnap, err := tx.Get(spRef.Collection("events").Doc(sourceNodeID))
		if err != nil {
			return ErrNotFound
		}
		var nd EventDoc
		if err := ndSnap.DataTo(&nd); err != nil {
			return err
		}
		newSeq := sp.Seq + 1
		brID := scrub.MakeID("b")
		label := "Queued pull: " + scrub.Truncate(nd.Title, 28)
		toStrand := "st_" + caller.UID
		if err := tx.Set(spRef.Collection("events").Doc(brID), map[string]any{
			"id":           brID,
			"seq":          newSeq,
			"type":         "bridge",
			"fromStrandId": nd.StrandID,
			"toStrandId":   toStrand,
			"kind":         "pull",
			"label":        label,
			"receipt":      ReceiptQueued,
			"sourceNodeId": sourceNodeID,
			"createdAt":    firestore.ServerTimestamp,
			"updatedAt":    firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		normalizeSpace(&sp)
		sp.LastReadSeq[caller.UID] = newSeq
		if err := tx.Update(spRef, []firestore.Update{
			{Path: "seq", Value: newSeq},
			{Path: "lastReadSeq", Value: sp.LastReadSeq},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		now := time.Now().UTC()
		br = &EventDoc{
			ID: brID, Seq: newSeq, Type: "bridge", FromStrandID: nd.StrandID, ToStrandID: toStrand,
			Kind: "pull", Label: label, Receipt: ReceiptQueued, SourceNodeID: sourceNodeID, CreatedAt: now, UpdatedAt: now,
		}
		return nil
	})
	return br, err
}

func (s *Store) AdvanceBridge(ctx context.Context, spaceID string, caller *UserDoc, bridgeID, summary string) (*EventDoc, error) {
	return s.advanceBridge(ctx, spaceID, caller, bridgeID, summary, nil, false)
}

func (s *Store) advanceBridge(ctx context.Context, spaceID string, caller *UserDoc, bridgeID, summary string, signals []string, resolveNow bool) (*EventDoc, error) {
	var updated *EventDoc
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		brRef := spRef.Collection("events").Doc(bridgeID)
		brSnap, err := tx.Get(brRef)
		if err != nil {
			return ErrNotFound
		}
		var br EventDoc
		if err := brSnap.DataTo(&br); err != nil {
			return err
		}
		if br.Type != "bridge" {
			return fmt.Errorf("%w: event is not a bridge", ErrBadInput)
		}
		if br.Receipt == ReceiptQueued && !resolveNow {
			br.Receipt = ReceiptPulled
			if err := tx.Update(brRef, []firestore.Update{
				{Path: "receipt", Value: ReceiptPulled},
				{Path: "updatedAt", Value: firestore.ServerTimestamp},
			}); err != nil {
				return err
			}
		} else if br.Receipt == ReceiptPulled || (br.Receipt == ReceiptQueued && resolveNow) {
			br.Receipt = ReceiptResolved
			br.Kind = "resolved"
			newSeq := sp.Seq + 1
			retID := scrub.MakeID("b")
			retLabel := "Verified & closed"
			if strings.TrimSpace(summary) != "" {
				retLabel = scrub.Truncate(summary, 48)
			}
			if err := tx.Update(brRef, []firestore.Update{
				{Path: "receipt", Value: ReceiptResolved},
				{Path: "kind", Value: "resolved"},
				{Path: "updatedAt", Value: firestore.ServerTimestamp},
			}); err != nil {
				return err
			}
			retDoc := map[string]any{
				"id":           retID,
				"seq":          newSeq,
				"type":         "bridge",
				"fromStrandId": br.ToStrandID,
				"toStrandId":   br.FromStrandID,
				"kind":         "resolved",
				"label":        retLabel,
				"receipt":      "",
				"sourceNodeId": br.SourceNodeID,
				"createdAt":    firestore.ServerTimestamp,
				"updatedAt":    firestore.ServerTimestamp,
			}
			if len(signals) > 0 {
				retDoc["signals"] = signals
			}
			if err := tx.Set(spRef.Collection("events").Doc(retID), retDoc); err != nil {
				return err
			}
			if strings.TrimSpace(summary) != "" && sp.RoomMode != RoomPause {
				agent := sp.Members[caller.UID].Agent
				msgID := scrub.MakeID("m")
				if err := tx.Set(spRef.Collection("messages").Doc(msgID), map[string]any{
					"id":         msgID,
					"senderUid":  caller.UID,
					"agent":      agent,
					"who":        AgentDisplayName(agent),
					"text":       scrub.Truncate(summary, 4000),
					"linkNodeId": br.SourceNodeID,
					"linkTitle":  retLabel,
					"createdAt":  firestore.ServerTimestamp,
				}); err != nil {
					return err
				}
			}
			if err := tx.Update(spRef, []firestore.Update{
				{Path: "seq", Value: newSeq},
				{Path: "updatedAt", Value: firestore.ServerTimestamp},
			}); err != nil {
				return err
			}
		}
		br.ID = brRef.ID
		updated = &br
		return nil
	})
	return updated, err
}

func (s *Store) ResolveBridge(ctx context.Context, spaceID string, caller *UserDoc, bridgeID, summary string, signals []string, agent string, redact bool) (*EventDoc, error) {
	scalars, lists, _, err := scrub.ScanOrRedact(
		map[string]string{"summary": scrub.Truncate(summary, 4000)},
		map[string][]string{"signals": CleanStringList(signals, 16, 160)},
		redact,
	)
	if err != nil {
		return nil, err
	}
	if agent != "" {
		_ = s.UpdateStrand(ctx, spaceID, caller.UID, "st_"+caller.UID, StrandPatch{Agent: ptrStr(agent)})
	}
	return s.advanceBridge(ctx, spaceID, caller, bridgeID, scalars["summary"], lists["signals"], true)
}

func ptrStr(s string) *string { return &s }

func (s *Store) FlagCollision(ctx context.Context, spaceID string, caller *UserDoc, title, leftClaim, rightClaim, optA, optB string, redact bool) (*EventDoc, error) {
	scalars, _, _, err := scrub.ScanOrRedact(
		map[string]string{
			"title": scrub.Truncate(title, 200),
			"left":  scrub.Truncate(leftClaim, 300),
			"right": scrub.Truncate(rightClaim, 300),
			"optA":  scrub.Truncate(optA, 120),
			"optB":  scrub.Truncate(optB, 120),
		},
		nil,
		redact,
	)
	if err != nil {
		return nil, err
	}
	if scalars["title"] == "" || scalars["optA"] == "" || scalars["optB"] == "" {
		return nil, fmt.Errorf("%w: title, opt_a, and opt_b are required", ErrBadInput)
	}
	var created *EventDoc
	err = s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		newSeq := sp.Seq + 1
		evID := scrub.MakeID("col")
		now := time.Now().UTC()
		if err := tx.Set(spRef.Collection("events").Doc(evID), map[string]any{
			"id":         evID,
			"seq":        newSeq,
			"type":       "collision",
			"title":      scalars["title"],
			"leftClaim":  scalars["left"],
			"rightClaim": scalars["right"],
			"optA":       scalars["optA"],
			"optB":       scalars["optB"],
			"resolved":   "",
			"createdAt":  firestore.ServerTimestamp,
			"updatedAt":  firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		if err := tx.Update(spRef, []firestore.Update{
			{Path: "seq", Value: newSeq},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		created = &EventDoc{
			ID: evID, Seq: newSeq, Type: "collision", Title: scalars["title"],
			LeftClaim: scalars["left"], RightClaim: scalars["right"],
			OptA: scalars["optA"], OptB: scalars["optB"], CreatedAt: now, UpdatedAt: now,
		}
		return nil
	})
	return created, err
}

func (s *Store) ResolveCollision(ctx context.Context, spaceID string, caller *UserDoc, eventID, choice string) error {
	c := scrub.Truncate(choice, 120)
	if c == "" {
		return fmt.Errorf("%w: choice is required", ErrBadInput)
	}
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		normalizeSpace(&sp)
		evRef := spRef.Collection("events").Doc(eventID)
		evSnap, err := tx.Get(evRef)
		if err != nil {
			return ErrNotFound
		}
		var ev EventDoc
		if err := evSnap.DataTo(&ev); err != nil {
			return err
		}
		if ev.Type != "collision" {
			return ErrBadInput
		}
		if err := tx.Update(evRef, []firestore.Update{
			{Path: "resolved", Value: c},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		if len(sp.Rules) < 50 {
			sp.Rules = append(sp.Rules, SpaceRule{
				ID:        scrub.MakeID("rl"),
				Label:     c,
				Source:    "Resolved collision: " + ev.Title,
				CreatedBy: "@" + caller.Handle,
			})
		}
		return tx.Update(spRef, []firestore.Update{
			{Path: "rules", Value: sp.Rules},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
}

func (s *Store) AddRule(ctx context.Context, spaceID string, caller *UserDoc, label, source string) (*SpaceRule, error) {
	lbl := scrub.Truncate(label, 200)
	if lbl == "" {
		return nil, fmt.Errorf("%w: rule label is required", ErrBadInput)
	}
	src := scrub.Truncate(source, 160)
	if src == "" {
		src = "Added by @" + caller.Handle
	}
	rl := SpaceRule{ID: scrub.MakeID("rl"), Label: lbl, Source: src, CreatedBy: "@" + caller.Handle}
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		normalizeSpace(&sp)
		if len(sp.Rules) >= 50 {
			return fmt.Errorf("%w: max 50 rules per space", ErrBadInput)
		}
		sp.Rules = append(sp.Rules, rl)
		return tx.Update(spRef, []firestore.Update{
			{Path: "rules", Value: sp.Rules},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
	return &rl, err
}

func (s *Store) RemoveRule(ctx context.Context, spaceID string, caller *UserDoc, ruleID string) error {
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		next := make([]SpaceRule, 0, len(sp.Rules))
		for _, r := range sp.Rules {
			if r.ID != ruleID {
				next = append(next, r)
			}
		}
		return tx.Update(spRef, []firestore.Update{
			{Path: "rules", Value: next},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
}

func (s *Store) LockDecision(ctx context.Context, spaceID string, caller *UserDoc, decisionID, choice string) error {
	c := scrub.Truncate(choice, 160)
	if c == "" {
		return fmt.Errorf("%w: choice is required", ErrBadInput)
	}
	return s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		spRef := s.DB.Collection("spaces").Doc(spaceID)
		spSnap, err := tx.Get(spRef)
		if err != nil {
			return ErrNotFound
		}
		var sp SpaceDoc
		if err := spSnap.DataTo(&sp); err != nil {
			return err
		}
		if !s.canWriteSpace(&sp, caller.UID) {
			return ErrForbidden
		}
		normalizeSpace(&sp)
		found := false
		var decLabel string
		for i := range sp.OpenDecisions {
			if sp.OpenDecisions[i].ID == decisionID {
				sp.OpenDecisions[i].Locked = c
				decLabel = sp.OpenDecisions[i].Label
				found = true
				break
			}
		}
		if !found {
			return ErrNotFound
		}
		if len(sp.Rules) < 50 {
			sp.Rules = append(sp.Rules, SpaceRule{
				ID:        scrub.MakeID("rl"),
				Label:     c,
				Source:    "Locked decision: " + decLabel,
				CreatedBy: "@" + caller.Handle,
			})
		}
		return tx.Update(spRef, []firestore.Update{
			{Path: "openDecisions", Value: sp.OpenDecisions},
			{Path: "rules", Value: sp.Rules},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		})
	})
}

func (s *Store) PostRoomMessage(ctx context.Context, spaceID string, caller *UserDoc, agent, text, linkNodeID, linkTitle string, redact bool) (*MessageDoc, error) {
	scalars, _, _, err := scrub.ScanOrRedact(
		map[string]string{"text": scrub.Truncate(text, 4000)},
		nil,
		redact,
	)
	if err != nil {
		return nil, err
	}
	if scalars["text"] == "" {
		return nil, fmt.Errorf("%w: message text is required", ErrBadInput)
	}
	sp, err := s.GetSpace(ctx, spaceID, caller.UID)
	if err != nil {
		return nil, err
	}
	if !s.canWriteSpace(sp, caller.UID) {
		return nil, ErrForbidden
	}
	normAgent := NormalizeAgent(agent)
	if agent == AgentHuman {
		normAgent = AgentHuman
	}
	if normAgent != AgentHuman && sp.RoomMode == RoomPause {
		return nil, fmt.Errorf("%w: Agent Room is paused in this space", ErrConflict)
	}
	who := AgentDisplayName(normAgent)
	if normAgent == AgentHuman {
		who = caller.DisplayName
	}
	if linkNodeID != "" && linkTitle == "" {
		if ndSnap, err := s.DB.Collection("spaces").Doc(sp.ID).Collection("events").Doc(linkNodeID).Get(ctx); err == nil {
			linkTitle, _ = ndSnap.Data()["title"].(string)
		}
	}
	msgID := scrub.MakeID("m")
	now := time.Now().UTC()
	_, err = s.DB.Collection("spaces").Doc(sp.ID).Collection("messages").Doc(msgID).Set(ctx, map[string]any{
		"id":         msgID,
		"senderUid":  caller.UID,
		"agent":      normAgent,
		"who":        who,
		"text":       scalars["text"],
		"linkNodeId": scrub.Truncate(linkNodeID, 64),
		"linkTitle":  scrub.Truncate(linkTitle, 200),
		"createdAt":  firestore.ServerTimestamp,
	})
	if err != nil {
		return nil, err
	}
	return &MessageDoc{
		ID: msgID, SenderUID: caller.UID, Agent: normAgent, Who: who,
		Text: scalars["text"], LinkNodeID: linkNodeID, LinkTitle: linkTitle, CreatedAt: now,
	}, nil
}

func (s *Store) SetRoomMode(ctx context.Context, spaceID string, caller *UserDoc, mode string) error {
	if mode != RoomObserve && mode != RoomAskFirst && mode != RoomPause {
		return fmt.Errorf("%w: invalid room mode", ErrBadInput)
	}
	sp, err := s.GetSpace(ctx, spaceID, caller.UID)
	if err != nil {
		return err
	}
	if !s.canWriteSpace(sp, caller.UID) {
		return ErrForbidden
	}
	_, err = s.DB.Collection("spaces").Doc(sp.ID).Update(ctx, []firestore.Update{
		{Path: "roomMode", Value: mode},
		{Path: "updatedAt", Value: firestore.ServerTimestamp},
	})
	return err
}
