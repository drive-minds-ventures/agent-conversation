package store

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	firebase "firebase.google.com/go/v4"
	fbauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrConflict  = errors.New("conflict")
	ErrBadInput  = errors.New("bad input")
)

type Store struct {
	Cfg  *config.Config
	Auth *fbauth.Client
	DB   *firestore.Client
}

func New(ctx context.Context, cfg *config.Config) (*Store, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: cfg.ProjectID})
	if err != nil {
		return nil, fmt.Errorf("firebase.NewApp: %w", err)
	}
	authClient, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("firebase auth client: %w", err)
	}
	// Always use NewClientWithDatabase for named Firestore Enterprise DB (agent-relay-db).
	db, err := firestore.NewClientWithDatabase(ctx, cfg.ProjectID, cfg.FirestoreDatabaseID)
	if err != nil {
		return nil, fmt.Errorf("firestore.NewClientWithDatabase(%s): %w", cfg.FirestoreDatabaseID, err)
	}
	return &Store{Cfg: cfg, Auth: authClient, DB: db}, nil
}

func (s *Store) Close() error {
	if s.DB != nil {
		return s.DB.Close()
	}
	return nil
}

func IsAdminEmail(email string) bool {
	return scrub.NormalizeEmail(email) == config.AdminEmail
}

func (s *Store) IsAllowedEmail(ctx context.Context, email string) (bool, error) {
	norm := scrub.NormalizeEmail(email)
	if norm == "" {
		return false, nil
	}
	if norm == config.AdminEmail {
		return true, nil
	}
	_, err := s.DB.Collection("allowed_emails").Doc(norm).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) ListAllowedEmails(ctx context.Context) ([]AllowedEmailDoc, error) {
	iter := s.DB.Collection("allowed_emails").Limit(100).Documents(ctx)
	defer iter.Stop()
	var out []AllowedEmailDoc
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var d AllowedEmailDoc
		if err := doc.DataTo(&d); err != nil {
			log.Printf("store: decode allowed_emails/%s: %v", doc.Ref.ID, err)
			continue
		}
		if d.Email == "" {
			d.Email = doc.Ref.ID
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (s *Store) AddAllowedEmail(ctx context.Context, email, addedBy string) error {
	norm := scrub.NormalizeEmail(email)
	if norm == "" || !strings.Contains(norm, "@") || len(norm) > 320 {
		return fmt.Errorf("%w: enter a valid Google email address", ErrBadInput)
	}
	if norm == config.AdminEmail {
		return nil
	}
	_, err := s.DB.Collection("allowed_emails").Doc(norm).Set(ctx, map[string]any{
		"email":     norm,
		"addedBy":   scrub.NormalizeEmail(addedBy),
		"createdAt": firestore.ServerTimestamp,
	})
	return err
}

func (s *Store) RemoveAllowedEmail(ctx context.Context, email string) error {
	norm := scrub.NormalizeEmail(email)
	if norm == "" || norm == config.AdminEmail {
		return fmt.Errorf("%w: cannot remove the relay owner", ErrBadInput)
	}
	if _, err := s.DB.Collection("allowed_emails").Doc(norm).Delete(ctx); err != nil {
		return err
	}
	// Stop live push to the removed person's Claude.
	triggers, err := s.DB.Collection("claude_triggers").Where("email", "==", norm).Documents(ctx).GetAll()
	if err != nil {
		return err
	}
	for _, doc := range triggers {
		if _, err := doc.Ref.Delete(ctx); err != nil {
			return err
		}
	}
	// Revoke all active V2 agent_tokens and V3 oauth_tokens belonging to removed email.
	for _, col := range []string{"agent_tokens", "oauth_tokens"} {
		for {
			iter := s.DB.Collection(col).Where("email", "==", norm).Where("revoked", "==", false).Limit(100).Documents(ctx)
			batch := s.DB.Batch()
			count := 0
			for {
				doc, err := iter.Next()
				if err == iterator.Done {
					break
				}
				if err != nil {
					iter.Stop()
					return err
				}
				batch.Update(doc.Ref, []firestore.Update{{Path: "revoked", Value: true}})
				count++
			}
			iter.Stop()
			if count == 0 {
				break
			}
			if _, err := batch.Commit(ctx); err != nil {
				return err
			}
			if count < 100 {
				break
			}
		}
	}
	return nil
}

func (s *Store) GetUser(ctx context.Context, uid string) (*UserDoc, error) {
	if uid == "" {
		return nil, ErrNotFound
	}
	doc, err := s.DB.Collection("users").Doc(uid).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var u UserDoc
	if err := doc.DataTo(&u); err != nil {
		return nil, err
	}
	u.UID = doc.Ref.ID
	if u.Aliases == nil {
		u.Aliases = []string{}
	}
	return &u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]UserDoc, error) {
	iter := s.DB.Collection("users").Limit(200).Documents(ctx)
	defer iter.Stop()
	var out []UserDoc
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var u UserDoc
		if err := doc.DataTo(&u); err != nil {
			log.Printf("store: decode users/%s: %v", doc.Ref.ID, err)
			continue
		}
		u.UID = doc.Ref.ID
		if u.Aliases == nil {
			u.Aliases = []string{}
		}
		out = append(out, u)
	}
	return out, nil
}

func cleanPhotoURL(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "https://") && len(s) <= 2048 {
		return s
	}
	return ""
}

func CleanStringList(items []string, maxItems, maxLen int) []string {
	out := make([]string, 0, len(items))
	for _, x := range items {
		t := scrub.Truncate(x, maxLen)
		if t != "" {
			out = append(out, t)
			if len(out) >= maxItems {
				break
			}
		}
	}
	return out
}

func CleanTags(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		norm := scrub.NormalizeTag(raw)
		if norm != "" && !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
			if len(out) >= 12 {
				break
			}
		}
	}
	return out
}

func (s *Store) InitProfile(ctx context.Context, uid, email, name, photoURL string) (*UserDoc, error) {
	if existing, err := s.GetUser(ctx, uid); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	baseHandle := scrub.NormalizeHandle(name)
	if baseHandle == "" {
		parts := strings.SplitN(email, "@", 2)
		baseHandle = scrub.NormalizeHandle(parts[0])
	}
	if baseHandle == "" {
		short := uid
		if len(short) > 6 {
			short = short[:6]
		}
		baseHandle = "user-" + strings.ToLower(short)
	}
	displayName := scrub.Truncate(name, 100)
	if displayName == "" {
		displayName = baseHandle
	}
	cleanPhoto := cleanPhotoURL(photoURL)

	var result *UserDoc
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		userRef := s.DB.Collection("users").Doc(uid)
		if snap, err := tx.Get(userRef); err == nil {
			var u UserDoc
			if err := snap.DataTo(&u); err != nil {
				return err
			}
			u.UID = uid
			result = &u
			return nil
		} else if status.Code(err) != codes.NotFound {
			return err
		}

		chosen := baseHandle
		if len(chosen) > 64 {
			chosen = chosen[:64]
		}
		handleRef := s.DB.Collection("handles").Doc(chosen)
		hSnap, err := tx.Get(handleRef)
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		if err == nil {
			if existingUID, _ := hSnap.Data()["uid"].(string); existingUID != uid {
				short := strings.ToLower(uid)
				if len(short) > 6 {
					short = short[:6]
				}
				prefix := baseHandle
				if len(prefix) > 56 {
					prefix = prefix[:56]
				}
				chosen = prefix + "-" + short
				handleRef = s.DB.Collection("handles").Doc(chosen)
				hSnap2, err2 := tx.Get(handleRef)
				if err2 != nil && status.Code(err2) != codes.NotFound {
					return err2
				}
				if err2 == nil {
					if eUID, _ := hSnap2.Data()["uid"].(string); eUID != uid {
						chosen = "user-" + scrub.RandomHex(4)
						handleRef = s.DB.Collection("handles").Doc(chosen)
					}
				}
			}
		}

		now := time.Now().UTC()
		if err := tx.Set(handleRef, map[string]any{
			"uid":       uid,
			"createdAt": firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		if err := tx.Set(userRef, map[string]any{
			"uid":         uid,
			"handle":      chosen,
			"displayName": displayName,
			"photoURL":    cleanPhoto,
			"aliases":     []string{},
			"activeAgent": "",
			"activeTopic": "",
			"lastSeenAt":  nil,
			"createdAt":   firestore.ServerTimestamp,
			"updatedAt":   firestore.ServerTimestamp,
		}); err != nil {
			return err
		}
		result = &UserDoc{
			UID:         uid,
			Handle:      chosen,
			DisplayName: displayName,
			PhotoURL:    cleanPhoto,
			Aliases:     []string{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		return nil
	})
	return result, err
}

func (s *Store) UpdateProfile(ctx context.Context, uid, rawHandle, rawDisplayName string, rawAliases []string) (*UserDoc, error) {
	newHandle := scrub.NormalizeHandle(rawHandle)
	if !scrub.IsValidHandle(newHandle) {
		return nil, fmt.Errorf("%w: handle must be lowercase letters, numbers, '-' or '_'", ErrBadInput)
	}
	displayName := scrub.Truncate(rawDisplayName, 100)
	if displayName == "" {
		return nil, fmt.Errorf("%w: display name is required", ErrBadInput)
	}
	aliases := CleanStringList(rawAliases, 10, 40)

	for _, alias := range aliases {
		norm := scrub.NormalizeHandle(alias)
		if norm == "" {
			continue
		}
		hSnap, err := s.DB.Collection("handles").Doc(norm).Get(ctx)
		if err != nil && status.Code(err) != codes.NotFound {
			return nil, err
		}
		if err == nil {
			if ownerUID, _ := hSnap.Data()["uid"].(string); ownerUID != uid {
				return nil, fmt.Errorf("%w: alias '%s' conflicts with @%s", ErrConflict, alias, norm)
			}
		}
	}

	var updated *UserDoc
	err := s.DB.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		userRef := s.DB.Collection("users").Doc(uid)
		userSnap, err := tx.Get(userRef)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return ErrNotFound
			}
			return err
		}
		var u UserDoc
		if err := userSnap.DataTo(&u); err != nil {
			return err
		}
		oldHandle := u.Handle
		newHandleRef := s.DB.Collection("handles").Doc(newHandle)
		if hSnap, err := tx.Get(newHandleRef); err == nil {
			if ownerUID, _ := hSnap.Data()["uid"].(string); ownerUID != uid {
				return fmt.Errorf("%w: handle @%s is already taken", ErrConflict, newHandle)
			}
		} else if status.Code(err) != codes.NotFound {
			return err
		}

		if newHandle != oldHandle {
			if err := tx.Set(newHandleRef, map[string]any{
				"uid":       uid,
				"createdAt": firestore.ServerTimestamp,
			}); err != nil {
				return err
			}
			if oldHandle != "" {
				if err := tx.Delete(s.DB.Collection("handles").Doc(oldHandle)); err != nil {
					return err
				}
			}
		}
		if err := tx.Update(userRef, []firestore.Update{
			{Path: "handle", Value: newHandle},
			{Path: "displayName", Value: displayName},
			{Path: "aliases", Value: aliases},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return err
		}
		u.UID = uid
		u.Handle = newHandle
		u.DisplayName = displayName
		u.Aliases = aliases
		u.UpdatedAt = time.Now().UTC()
		updated = &u
		return nil
	})
	return updated, err
}

func (s *Store) ResolveRecipient(ctx context.Context, query string) (*UserDoc, error) {
	raw := strings.TrimSpace(query)
	if raw == "" {
		return nil, fmt.Errorf("%w: recipient handle or name is required", ErrBadInput)
	}
	norm := scrub.NormalizeHandle(raw)
	lower := strings.ToLower(raw)
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].UID == raw {
			return &users[i], nil
		}
	}
	for i := range users {
		if norm != "" && users[i].Handle == norm {
			return &users[i], nil
		}
	}
	var byAlias []UserDoc
	for _, u := range users {
		for _, a := range u.Aliases {
			if strings.ToLower(a) == lower || (norm != "" && scrub.NormalizeHandle(a) == norm) {
				byAlias = append(byAlias, u)
				break
			}
		}
	}
	if len(byAlias) == 1 {
		return &byAlias[0], nil
	}
	if len(byAlias) > 1 {
		return nil, fmt.Errorf("%w: multiple teammates share alias '%s'", ErrConflict, raw)
	}
	var partial []UserDoc
	for _, u := range users {
		hay := strings.ToLower(u.Handle + " " + u.DisplayName + " " + strings.Join(u.Aliases, " "))
		if strings.Contains(hay, lower) || (norm != "" && strings.Contains(hay, norm)) {
			partial = append(partial, u)
		}
	}
	if len(partial) == 1 {
		return &partial[0], nil
	}
	if len(partial) > 1 {
		return nil, fmt.Errorf("%w: multiple teammates matched '%s'; pass an exact @handle", ErrConflict, raw)
	}
	return nil, fmt.Errorf("%w: no teammate matched '%s'", ErrNotFound, raw)
}

func (s *Store) ListTokens(ctx context.Context, uid string) ([]TokenMeta, error) {
	iter := s.DB.Collection("agent_tokens").Where("uid", "==", uid).Limit(50).Documents(ctx)
	defer iter.Stop()
	var out []TokenMeta
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		data := doc.Data()
		if rev, _ := data["revoked"].(bool); rev {
			continue
		}
		prefix, _ := data["prefix"].(string)
		label, _ := data["label"].(string)
		created, _ := data["createdAt"].(time.Time)
		out = append(out, TokenMeta{ID: doc.Ref.ID, Prefix: prefix, Label: label, CreatedAt: created})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *Store) CreateToken(ctx context.Context, uid, email, label string) (id, rawToken, prefix string, err error) {
	existing, err := s.ListTokens(ctx, uid)
	if err != nil {
		return "", "", "", err
	}
	if len(existing) >= MaxTokens {
		return "", "", "", fmt.Errorf("%w: maximum of %d active agent tokens reached", ErrBadInput, MaxTokens)
	}
	lbl := scrub.Truncate(label, 64)
	if lbl == "" {
		lbl = "Agent CLI"
	}
	rawToken = "ar_" + scrub.RandomHex(32)
	id = scrub.SHA256Hex(rawToken)
	prefix = rawToken[:11]
	_, err = s.DB.Collection("agent_tokens").Doc(id).Set(ctx, map[string]any{
		"uid":       uid,
		"email":     scrub.NormalizeEmail(email),
		"prefix":    prefix,
		"label":     lbl,
		"revoked":   false,
		"createdAt": firestore.ServerTimestamp,
	})
	return id, rawToken, prefix, err
}

func (s *Store) RevokeToken(ctx context.Context, uid, tokenID string) error {
	if len(tokenID) != 64 {
		return ErrNotFound
	}
	ref := s.DB.Collection("agent_tokens").Doc(tokenID)
	snap, err := ref.Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return ErrNotFound
		}
		return err
	}
	ownerUID, _ := snap.Data()["uid"].(string)
	if ownerUID != uid {
		return ErrNotFound
	}
	_, err = ref.Update(ctx, []firestore.Update{{Path: "revoked", Value: true}})
	return err
}

func (s *Store) VerifyAgentToken(ctx context.Context, rawToken string) (uid, email string, err error) {
	hash := scrub.SHA256Hex(rawToken)
	snap, err := s.DB.Collection("agent_tokens").Doc(hash).Get(ctx)
	if err != nil {
		return "", "", err
	}
	data := snap.Data()
	if rev, _ := data["revoked"].(bool); rev {
		return "", "", ErrForbidden
	}
	uid, _ = data["uid"].(string)
	email, _ = data["email"].(string)
	email = scrub.NormalizeEmail(email)
	if uid == "" || email == "" {
		return "", "", ErrForbidden
	}
	allowed, err := s.IsAllowedEmail(ctx, email)
	if err != nil || !allowed {
		return "", "", ErrForbidden
	}
	return uid, email, nil
}

// V2 Packet compatibility helpers

type CreatePacketInput struct {
	Sender        *UserDoc
	Recipient     *UserDoc
	Kind          string
	Goal          string
	Summary       string
	Decisions     []string
	DeadEnds      []string
	OpenQuestions []string
	NextAction    *string
	Tags          []string
	Workspace     *WorkspaceInfo
	ThreadID      string
	InReplyTo     string
	RedactSecrets bool
}

func (s *Store) CreatePacket(ctx context.Context, in CreatePacketInput) (map[string]any, error) {
	if in.Sender.UID == in.Recipient.UID {
		return nil, fmt.Errorf("%w: cannot send a 1:1 packet to yourself", ErrBadInput)
	}
	nextAct := ""
	if in.NextAction != nil {
		nextAct = scrub.Truncate(*in.NextAction, 1000)
	}
	wsDiff, wsRepro := "", ""
	if in.Workspace != nil {
		if in.Workspace.Diff != nil {
			wsDiff = *in.Workspace.Diff
		}
		if in.Workspace.ReproCommand != nil {
			wsRepro = *in.Workspace.ReproCommand
		}
	}
	cleanScalar, cleanLists, findings, err := scrub.ScanOrRedact(
		map[string]string{
			"goal":                   scrub.Truncate(in.Goal, 300),
			"summary":                scrub.Truncate(in.Summary, 8000),
			"nextAction":             nextAct,
			"workspace.diff":         wsDiff,
			"workspace.reproCommand": wsRepro,
		},
		map[string][]string{
			"decisions":     CleanStringList(in.Decisions, 30, 1000),
			"deadEnds":      CleanStringList(in.DeadEnds, 30, 1000),
			"openQuestions": CleanStringList(in.OpenQuestions, 30, 1000),
		},
		in.RedactSecrets,
	)
	if err != nil {
		return nil, err
	}
	if cleanScalar["goal"] == "" {
		return nil, fmt.Errorf("%w: a concise goal/question title is required", ErrBadInput)
	}

	participants := []string{in.Sender.UID, in.Recipient.UID}
	sort.Strings(participants)
	id := fmt.Sprintf("%010s%s", strings.ToLower(fmt.Sprintf("%x", time.Now().UnixMilli())), scrub.RandomHex(6))
	if len(id) > 26 {
		id = id[:26]
	}
	resolvedThread := id
	var resolvedInReplyTo *string

	if in.InReplyTo != "" {
		pid := scrub.NormalizeHandle(in.InReplyTo)
		pSnap, err := s.DB.Collection("packets").Doc(pid).Get(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: referenced parent packet not found", ErrNotFound)
		}
		var parent PacketDoc
		if err := pSnap.DataTo(&parent); err != nil {
			return nil, err
		}
		sort.Strings(parent.Participants)
		if len(parent.Participants) != 2 || parent.Participants[0] != participants[0] || parent.Participants[1] != participants[1] {
			return nil, fmt.Errorf("%w: cannot reply into a thread between different participants", ErrForbidden)
		}
		resolvedThread = parent.ThreadID
		pID := parent.ID
		resolvedInReplyTo = &pID
	} else if in.ThreadID != "" {
		tid := scrub.NormalizeHandle(in.ThreadID)
		tSnap, err := s.DB.Collection("packets").Doc(tid).Get(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: referenced thread not found", ErrNotFound)
		}
		var root PacketDoc
		if err := tSnap.DataTo(&root); err != nil {
			return nil, err
		}
		sort.Strings(root.Participants)
		if len(root.Participants) != 2 || root.Participants[0] != participants[0] || root.Participants[1] != participants[1] {
			return nil, fmt.Errorf("%w: cannot post into a thread between different participants", ErrForbidden)
		}
		resolvedThread = root.ThreadID
	}

	var naPtr *string
	if cleanScalar["nextAction"] != "" {
		v := cleanScalar["nextAction"]
		naPtr = &v
	}
	var ws *WorkspaceInfo
	if in.Workspace != nil {
		ws = &WorkspaceInfo{
			Repo:    scrub.SanitizeRemoteURL(in.Workspace.Repo),
			Branch:  scrub.Truncate(in.Workspace.Branch, 200),
			BaseSha: scrub.Truncate(in.Workspace.BaseSha, 64),
		}
		if cleanScalar["workspace.diff"] != "" {
			v := scrub.Truncate(cleanScalar["workspace.diff"], 51200)
			ws.Diff = &v
		}
		if cleanScalar["workspace.reproCommand"] != "" {
			v := scrub.Truncate(cleanScalar["workspace.reproCommand"], 1000)
			ws.ReproCommand = &v
		}
	}

	kind := in.Kind
	if kind != "question" && kind != "note" {
		kind = "handoff"
	}

	_, err = s.DB.Collection("packets").Doc(id).Set(ctx, map[string]any{
		"id":            id,
		"threadId":      resolvedThread,
		"inReplyTo":     resolvedInReplyTo,
		"kind":          kind,
		"status":        "open",
		"fromUid":       in.Sender.UID,
		"fromHandle":    in.Sender.Handle,
		"toUid":         in.Recipient.UID,
		"toHandle":      in.Recipient.Handle,
		"participants":  participants,
		"goal":          cleanScalar["goal"],
		"summary":       cleanScalar["summary"],
		"decisions":     cleanLists["decisions"],
		"deadEnds":      cleanLists["deadEnds"],
		"openQuestions": cleanLists["openQuestions"],
		"nextAction":    naPtr,
		"tags":          CleanTags(in.Tags),
		"workspace":     ws,
		"createdAt":     firestore.ServerTimestamp,
		"updatedAt":     firestore.ServerTimestamp,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":                id,
		"thread_id":         resolvedThread,
		"in_reply_to":       resolvedInReplyTo,
		"kind":              kind,
		"status":            "open",
		"from":              in.Sender.Handle,
		"to":                in.Recipient.Handle,
		"goal":              cleanScalar["goal"],
		"redacted_findings": findings,
		"copyable_ping":     "pick up " + id,
	}, nil
}

func (s *Store) ListPackets(ctx context.Context, uid, direction, kind, pStatus, tag, threadID string, limit int) ([]PacketDoc, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	iter := s.DB.Collection("packets").Where("participants", "array-contains", uid).Limit(200).Documents(ctx)
	defer iter.Stop()
	normTag := scrub.NormalizeTag(tag)
	normThread := scrub.NormalizeHandle(threadID)

	var out []PacketDoc
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		var p PacketDoc
		if err := doc.DataTo(&p); err != nil {
			log.Printf("store: decode packets/%s: %v", doc.Ref.ID, err)
			continue
		}
		if direction == "inbox" && p.ToUID != uid {
			continue
		}
		if direction == "sent" && p.FromUID != uid {
			continue
		}
		if kind != "" && p.Kind != kind {
			continue
		}
		if pStatus != "" && p.Status != pStatus {
			continue
		}
		if normTag != "" {
			found := false
			for _, t := range p.Tags {
				if t == normTag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if normThread != "" && p.ThreadID != normThread {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) AcceptPacket(ctx context.Context, uid, packetID string) (*PacketDoc, error) {
	id := scrub.NormalizeHandle(packetID)
	if id == "" {
		return nil, ErrNotFound
	}
	ref := s.DB.Collection("packets").Doc(id)
	snap, err := ref.Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var p PacketDoc
	if err := snap.DataTo(&p); err != nil {
		return nil, err
	}
	member := false
	for _, part := range p.Participants {
		if part == uid {
			member = true
			break
		}
	}
	if !member {
		return nil, ErrNotFound
	}
	if p.ToUID == uid && p.Status == "open" {
		if _, err := ref.Update(ctx, []firestore.Update{
			{Path: "status", Value: "accepted"},
			{Path: "updatedAt", Value: firestore.ServerTimestamp},
		}); err != nil {
			return nil, err
		}
		p.Status = "accepted"
	}
	return &p, nil
}

func (s *Store) RegisterSession(ctx context.Context, uid, agentName, topic string) error {
	_, err := s.DB.Collection("users").Doc(uid).Update(ctx, []firestore.Update{
		{Path: "activeAgent", Value: scrub.Truncate(agentName, 64)},
		{Path: "activeTopic", Value: scrub.Truncate(topic, 240)},
		{Path: "lastSeenAt", Value: firestore.ServerTimestamp},
		{Path: "updatedAt", Value: firestore.ServerTimestamp},
	})
	return err
}
