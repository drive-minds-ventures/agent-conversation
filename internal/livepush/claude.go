// Package livepush starts a teammate's Claude scheduled task (a "routine") when something arrives for them.
package livepush

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	claudeAPI = "https://api.anthropic.com"
	// Claude ships breaking changes to /fire behind new dated beta headers, so this one pins the behavior.
	claudeBeta    = "experimental-cc-routine-2026-04-01"
	claudeVersion = "2023-06-01"
	// The push waits for this call, because Cloud Run may stop CPU once a response is sent.
	fireTimeout = 8 * time.Second
)

var (
	routineIDRe   = regexp.MustCompile(`^trig_[A-Za-z0-9]{8,64}$`)
	routinePathRe = regexp.MustCompile(`^/v1/claude_code/routines/(trig_[A-Za-z0-9]{8,64})/fire/?$`)
	fireTokenRe   = regexp.MustCompile(`^sk-ant-[A-Za-z0-9_-]{20,500}$`)
)

// ParseRoutineID takes the Fire URL from Claude, or a bare trig_ ID. Only the ID is kept and the URL is
// rebuilt from a constant, so a saved value can never point the server at another host.
func ParseRoutineID(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if routineIDRe.MatchString(s) {
		return s, true
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host != "api.anthropic.com" || u.User != nil {
		return "", false
	}
	m := routinePathRe.FindStringSubmatch(u.Path)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func ValidFireToken(token string) bool { return fireTokenRe.MatchString(token) }

// FireError is a refusal from Claude. Message is written for the routine's owner and holds no secrets.
type FireError struct {
	Status  int
	Message string
}

func (e *FireError) Error() string { return e.Message }

// NeedsNewToken reports whether firing again is pointless until the owner reconnects.
func (e *FireError) NeedsNewToken() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusNotFound
}

type ClaudeClient struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClaudeClient() *ClaudeClient {
	return &ClaudeClient{
		BaseURL: claudeAPI,
		HTTP: &http.Client{
			Timeout:       fireTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Fire starts one new Claude session and returns its URL. It never retries: Claude has no idempotency key
// for this call, so a retry after a timeout could start a second session.
func (c *ClaudeClient) Fire(ctx context.Context, routineID, token, text string) (string, error) {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/claude_code/routines/"+routineID+"/fire", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-version", claudeVersion)
	req.Header.Set("anthropic-beta", claudeBeta)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", &FireError{Message: "Could not reach Claude, or it took too long to answer."}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		return "", &FireError{Status: resp.StatusCode, Message: explain(resp.StatusCode)}
	}
	var out struct {
		SessionURL string `json:"claude_code_session_url"`
	}
	_ = json.Unmarshal(raw, &out)
	if !strings.HasPrefix(out.SessionURL, "https://claude.ai/") {
		out.SessionURL = "" // shown as a link in the app
	}
	return out.SessionURL, nil
}

func explain(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "Claude refused the call. Check that the scheduled task isn't paused."
	case http.StatusUnauthorized:
		return "Claude didn't accept the token. Generate a new one and save it here."
	case http.StatusForbidden:
		return "This Claude account can't use API triggers."
	case http.StatusNotFound:
		return "Claude can't find this scheduled task. It may have been deleted."
	case http.StatusTooManyRequests:
		return "Claude's hourly limit for this scheduled task was reached."
	default:
		return fmt.Sprintf("Claude had a problem (HTTP %d).", status)
	}
}
