package store

import "time"

const (
	AgentAG     = "ag"
	AgentClaude = "claude"
	AgentGPT    = "gpt"
	AgentHuman  = "human"

	RoleOwner    = "owner"
	RoleMember   = "member"
	RoleReadOnly = "read_only"

	SpaceDirect = "direct"
	SpaceGroup  = "group"

	RoomObserve  = "Observe"
	RoomAskFirst = "Ask first"
	RoomPause    = "Pause"

	CadenceAuto   = "Auto"
	CadenceManual = "Manual"
	CadencePaused = "Paused"

	ReceiptQueued   = "queued"
	ReceiptPulled   = "pulled"
	ReceiptResolved = "resolved"

	OnlineWindow = 15 * time.Minute
	SessionTTL   = 2 * time.Hour
	MaxTokens    = 10
)

type UserDoc struct {
	UID         string     `firestore:"uid" json:"uid"`
	Handle      string     `firestore:"handle" json:"handle"`
	DisplayName string     `firestore:"displayName" json:"displayName"`
	PhotoURL    string     `firestore:"photoURL" json:"photoURL"`
	Aliases     []string   `firestore:"aliases" json:"aliases"`
	ActiveAgent string     `firestore:"activeAgent" json:"activeAgent"`
	ActiveTopic string     `firestore:"activeTopic" json:"activeTopic"`
	LastSeenAt  *time.Time `firestore:"lastSeenAt" json:"lastSeenAt"`
	CreatedAt   time.Time  `firestore:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time  `firestore:"updatedAt" json:"updatedAt"`
}

type AllowedEmailDoc struct {
	Email     string    `firestore:"email" json:"email"`
	AddedBy   string    `firestore:"addedBy" json:"addedBy"`
	CreatedAt time.Time `firestore:"createdAt" json:"createdAt"`
}

type TokenMeta struct {
	ID        string    `json:"id"`
	Prefix    string    `json:"prefix"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

type SpaceMember struct {
	UID         string `firestore:"uid" json:"uid"`
	Handle      string `firestore:"handle" json:"handle"`
	DisplayName string `firestore:"displayName" json:"displayName"`
	Role        string `firestore:"role" json:"role"`
	Agent       string `firestore:"agent" json:"agent"`
}

type SpaceRule struct {
	ID        string `firestore:"id" json:"id"`
	Label     string `firestore:"label" json:"label"`
	Source    string `firestore:"source" json:"source"`
	CreatedBy string `firestore:"createdBy" json:"createdBy"`
}

type OpenDecision struct {
	ID     string `firestore:"id" json:"id"`
	Label  string `firestore:"label" json:"label"`
	OptA   string `firestore:"optA" json:"optA"`
	OptB   string `firestore:"optB" json:"optB"`
	Locked string `firestore:"locked" json:"locked"`
}

type SpaceDoc struct {
	ID            string                 `firestore:"id" json:"id"`
	Kind          string                 `firestore:"kind" json:"kind"`
	Name          string                 `firestore:"name" json:"name"`
	OwnerUID      string                 `firestore:"ownerUid" json:"ownerUid"`
	MemberUIDs    []string               `firestore:"memberUids" json:"memberUids"`
	Members       map[string]SpaceMember `firestore:"members" json:"members"`
	Rules         []SpaceRule            `firestore:"rules" json:"rules"`
	OpenDecisions []OpenDecision         `firestore:"openDecisions" json:"openDecisions"`
	RoomMode      string                 `firestore:"roomMode" json:"roomMode"`
	InviteCode    string                 `firestore:"inviteCode" json:"inviteCode"`
	Seq           int64                  `firestore:"seq" json:"seq"`
	LastReadSeq   map[string]int64       `firestore:"lastReadSeq" json:"lastReadSeq"`
	CreatedAt     time.Time              `firestore:"createdAt" json:"createdAt"`
	UpdatedAt     time.Time              `firestore:"updatedAt" json:"updatedAt"`
}

type StrandDoc struct {
	ID          string     `firestore:"id" json:"id"`
	UID         string     `firestore:"uid" json:"uid"`
	Handle      string     `firestore:"handle" json:"handle"`
	Person      string     `firestore:"person" json:"person"`
	Agent       string     `firestore:"agent" json:"agent"`
	LastSeenAt  *time.Time `firestore:"lastSeenAt" json:"lastSeenAt"`
	Focus       string     `firestore:"focus" json:"focus"`
	ThreadLabel string     `firestore:"threadLabel" json:"threadLabel"`
	Cadence     string     `firestore:"cadence" json:"cadence"`
	Detached    bool       `firestore:"detached" json:"detached"`
	CursorSeq   int64      `firestore:"cursorSeq" json:"cursorSeq"`
	Order       int        `firestore:"order" json:"order"`
	UpdatedAt   time.Time  `firestore:"updatedAt" json:"updatedAt"`
}

type EventDoc struct {
	ID           string    `firestore:"id" json:"id"`
	Seq          int64     `firestore:"seq" json:"seq"`
	Type         string    `firestore:"type" json:"type"` // node | bridge | collision
	StrandID     string    `firestore:"strandId,omitempty" json:"strandId,omitempty"`
	AuthorUID    string    `firestore:"authorUid,omitempty" json:"authorUid,omitempty"`
	Kind         string    `firestore:"kind,omitempty" json:"kind,omitempty"`
	Title        string    `firestore:"title,omitempty" json:"title,omitempty"`
	Summary      string    `firestore:"summary,omitempty" json:"summary,omitempty"`
	Detail       string    `firestore:"detail,omitempty" json:"detail,omitempty"`
	Signals      []string  `firestore:"signals,omitempty" json:"signals,omitempty"`
	FromStrandID string    `firestore:"fromStrandId,omitempty" json:"fromStrandId,omitempty"`
	ToStrandID   string    `firestore:"toStrandId,omitempty" json:"toStrandId,omitempty"`
	Label        string    `firestore:"label,omitempty" json:"label,omitempty"`
	Receipt      string    `firestore:"receipt,omitempty" json:"receipt,omitempty"`
	SourceNodeID string    `firestore:"sourceNodeId,omitempty" json:"sourceNodeId,omitempty"`
	LeftClaim    string    `firestore:"leftClaim,omitempty" json:"leftClaim,omitempty"`
	RightClaim   string    `firestore:"rightClaim,omitempty" json:"rightClaim,omitempty"`
	OptA         string    `firestore:"optA,omitempty" json:"optA,omitempty"`
	OptB         string    `firestore:"optB,omitempty" json:"optB,omitempty"`
	Resolved     string    `firestore:"resolved,omitempty" json:"resolved,omitempty"`
	CreatedAt    time.Time `firestore:"createdAt" json:"createdAt"`
	UpdatedAt    time.Time `firestore:"updatedAt" json:"updatedAt"`
}

type MessageDoc struct {
	ID         string    `firestore:"id" json:"id"`
	SenderUID  string    `firestore:"senderUid" json:"senderUid"`
	Agent      string    `firestore:"agent" json:"agent"`
	Who        string    `firestore:"who" json:"who"`
	Text       string    `firestore:"text" json:"text"`
	LinkNodeID string    `firestore:"linkNodeId" json:"linkNodeId"`
	LinkTitle  string    `firestore:"linkTitle" json:"linkTitle"`
	CreatedAt  time.Time `firestore:"createdAt" json:"createdAt"`
}

type InviteDoc struct {
	ID         string    `firestore:"id" json:"id"`
	SpaceID    string    `firestore:"spaceId" json:"spaceId"`
	SpaceName  string    `firestore:"spaceName" json:"spaceName"`
	FromUID    string    `firestore:"fromUid" json:"fromUid"`
	FromHandle string    `firestore:"fromHandle" json:"fromHandle"`
	FromAgent  string    `firestore:"fromAgent" json:"fromAgent"`
	ToUID      string    `firestore:"toUid" json:"toUid"`
	ToHandle   string    `firestore:"toHandle" json:"toHandle"`
	Status     string    `firestore:"status" json:"status"` // pending | accepted | declined
	CreatedAt  time.Time `firestore:"createdAt" json:"createdAt"`
	UpdatedAt  time.Time `firestore:"updatedAt" json:"updatedAt"`
}

// V2 Packet compatibility structs
type WorkspaceInfo struct {
	Repo         string  `firestore:"repo" json:"repo"`
	Branch       string  `firestore:"branch" json:"branch"`
	BaseSha      string  `firestore:"baseSha" json:"baseSha"`
	Diff         *string `firestore:"diff" json:"diff"`
	ReproCommand *string `firestore:"reproCommand" json:"reproCommand"`
}

type PacketDoc struct {
	ID            string         `firestore:"id" json:"id"`
	ThreadID      string         `firestore:"threadId" json:"threadId"`
	InReplyTo     *string        `firestore:"inReplyTo" json:"inReplyTo"`
	Kind          string         `firestore:"kind" json:"kind"`
	Status        string         `firestore:"status" json:"status"`
	FromUID       string         `firestore:"fromUid" json:"fromUid"`
	FromHandle    string         `firestore:"fromHandle" json:"fromHandle"`
	ToUID         string         `firestore:"toUid" json:"toUid"`
	ToHandle      string         `firestore:"toHandle" json:"toHandle"`
	Participants  []string       `firestore:"participants" json:"participants"`
	Goal          string         `firestore:"goal" json:"goal"`
	Summary       string         `firestore:"summary" json:"summary"`
	Decisions     []string       `firestore:"decisions" json:"decisions"`
	DeadEnds      []string       `firestore:"deadEnds" json:"deadEnds"`
	OpenQuestions []string       `firestore:"openQuestions" json:"openQuestions"`
	NextAction    *string        `firestore:"nextAction" json:"nextAction"`
	Tags          []string       `firestore:"tags" json:"tags"`
	Workspace     *WorkspaceInfo `firestore:"workspace" json:"workspace"`
	CreatedAt     time.Time      `firestore:"createdAt" json:"createdAt"`
	UpdatedAt     time.Time      `firestore:"updatedAt" json:"updatedAt"`
}

// NormalizeAgent maps free-form agent labels into canonical UI keys.
func NormalizeAgent(raw string) string {
	l := lowerTrim(raw)
	switch {
	case containsAny(l, "claude", "anthropic"):
		return AgentClaude
	case containsAny(l, "gpt", "openai", "chatgpt"):
		return AgentGPT
	case l == AgentHuman:
		return AgentHuman
	default:
		return AgentAG
	}
}

func AgentDisplayName(agent string) string {
	switch agent {
	case AgentClaude:
		return "Claude"
	case AgentGPT:
		return "ChatGPT"
	case AgentHuman:
		return "You"
	default:
		return "Antigravity"
	}
}

func lowerTrim(s string) string {
	out := make([]byte, 0, len(s))
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n') {
		end--
	}
	for i := start; i < end; i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return string(out)
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) == 0 || len(sub) > len(s) {
			continue
		}
		for i := 0; i <= len(s)-len(sub); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
