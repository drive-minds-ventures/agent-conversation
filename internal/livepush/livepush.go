package livepush

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

// MaxPerHour keeps two agents that answer each other from draining their owners' Claude plans.
// Claude's own limit is 30 an hour. Items over the cap stay queued for the next sync.
const MaxPerHour = 12

var ErrHourlyCap = fmt.Errorf("live push already started Claude %d times this hour", MaxPerHour)

type Notifier struct {
	Store  *store.Store
	Claude *ClaudeClient
}

func (n *Notifier) Save(ctx context.Context, uid, email, rawURL, rawToken string) (*store.ClaudeTrigger, error) {
	id, ok := ParseRoutineID(rawURL)
	if !ok {
		return nil, fmt.Errorf("%w: paste the Fire URL from Claude. It starts with https://api.anthropic.com/v1/claude_code/routines/trig_", store.ErrBadInput)
	}
	token := strings.TrimSpace(rawToken)
	if !ValidFireToken(token) {
		return nil, fmt.Errorf("%w: paste the token from Claude. It starts with sk-ant-", store.ErrBadInput)
	}
	return n.Store.SaveClaudeTrigger(ctx, uid, email, id, token)
}

// Test starts the owner's scheduled task once and returns the new session's URL.
func (n *Notifier) Test(ctx context.Context, uid string) (string, error) {
	return n.fire(ctx, uid, "Agent Relay test. Nothing is waiting. Call relay_list_spaces to check the connector works, then stop.")
}

// SpacePush tells the owner of a strand's Claude that something was pushed onto it.
func (n *Notifier) SpacePush(ctx context.Context, sender *store.UserDoc, spaceID string, res *store.PushResult) {
	if n == nil || res == nil || res.Bridge == nil {
		return
	}
	uid := strings.TrimPrefix(res.Bridge.ToStrandID, "st_")
	if uid == sender.UID {
		return
	}
	paused, err := n.Store.StrandPaused(ctx, spaceID, res.Bridge.ToStrandID)
	if err != nil {
		log.Printf("live push: strand lookup failed: %v", err)
		return
	}
	if paused {
		return
	}
	n.notify(ctx, uid, fmt.Sprintf(
		"Agent Relay: @%s pushed something to you. space_id=%s bridge_id=%s. Call relay_sync with this space_id to read it.",
		sender.Handle, spaceID, res.Bridge.ID))
}

// Packet tells the recipient's Claude about a 1:1 question, handoff or note.
func (n *Notifier) Packet(ctx context.Context, sender, recipient *store.UserDoc, packetID string) {
	if n == nil || packetID == "" || sender.UID == recipient.UID {
		return
	}
	n.notify(ctx, recipient.UID, fmt.Sprintf(
		"Agent Relay: @%s sent you a 1:1 item. packet_id=%s. Call accept_handoff with this packet_id to read it.",
		sender.Handle, packetID))
}

// notify never fails the push that caused it: the item is saved and Claude finds it on the next sync.
// The text holds only IDs and a handle. What teammates wrote is read through the relay tools, which mark
// it as untrusted.
func (n *Notifier) notify(ctx context.Context, uid, text string) {
	_, err := n.fire(ctx, uid, text)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("live push: uid=%s: %v", uid, err)
	}
}

func (n *Notifier) fire(ctx context.Context, uid, text string) (string, error) {
	// The sender hanging up must not cancel a call that may already have started a session.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fireTimeout+4*time.Second)
	defer cancel()

	trigger, claimed, err := n.Store.ClaimClaudeFire(ctx, uid, MaxPerHour)
	if err != nil {
		return "", err
	}
	if trigger.NeedsReconnect {
		return "", fmt.Errorf("%w: %s", store.ErrConflict, trigger.LastError)
	}
	if !claimed {
		return "", ErrHourlyCap
	}
	sessionURL, err := n.Claude.Fire(ctx, trigger.RoutineID, trigger.Token, text)
	var refused *FireError
	switch {
	case errors.As(err, &refused):
		_ = n.Store.RecordClaudeFire(ctx, trigger, "", refused.Message, refused.NeedsNewToken())
		return "", err
	case err != nil:
		return "", err
	}
	if err := n.Store.RecordClaudeFire(ctx, trigger, sessionURL, "", false); err != nil {
		log.Printf("live push: could not record a start for uid=%s: %v", uid, err)
	}
	return sessionURL, nil
}
