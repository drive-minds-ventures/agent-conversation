package relaymcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"cloud.google.com/go/firestore"

	"github.com/drive-minds-ventures/agent-conversation/internal/auth"
	"github.com/drive-minds-ventures/agent-conversation/internal/config"
	"github.com/drive-minds-ventures/agent-conversation/internal/livepush"
	"github.com/drive-minds-ventures/agent-conversation/internal/scrub"
	"github.com/drive-minds-ventures/agent-conversation/internal/store"
)

// Every tool that sends something to a teammate starts their Claude. Needs the Firestore emulator.
func TestSendingToolsStartRecipientsClaude(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := firestore.NewClient(ctx, "demo-"+scrub.RandomHex(6))
	check(err)
	defer db.Close()
	st := &store.Store{Cfg: &config.Config{}, DB: db}

	starts := 0
	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		starts++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer claude.Close()
	client := livepush.NewClaudeClient()
	client.BaseURL = claude.URL
	h := NewHandler(st, &auth.Authenticator{Store: st})
	h.Push = &livepush.Notifier{Store: st, Claude: client}

	tokens := map[string]string{}
	for _, name := range []string{"alice", "bob"} {
		email := name + "@example.com"
		check(st.AddAllowedEmail(ctx, email, ""))
		_, err := st.InitProfile(ctx, "u-"+name, email, name, "")
		check(err)
		_, tokens[name], _, err = st.CreateToken(ctx, "u-"+name, email, "")
		check(err)
		_, err = h.Push.Save(ctx, "u-"+name, email, "trig_01ABCDEFGH", "sk-ant-"+strings.Repeat("x", 30))
		check(err)
	}
	alice, err := st.GetUser(ctx, "u-alice")
	check(err)
	space, _, err := st.CreateSpace(ctx, alice, store.SpaceDirect, "", "bob")
	check(err)

	call := func(as, tool string, args map[string]any) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args},
		})
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+tokens[as])
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct{ Text string }
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Result.IsError || len(out.Result.Content) == 0 {
			t.Fatalf("%s: %s", tool, rec.Body.String())
		}
		return out.Result.Content[0].Text
	}
	expect := func(want int, after string) {
		t.Helper()
		if starts != want {
			t.Fatalf("after %s: %d starts, want %d", after, starts, want)
		}
	}

	call("alice", "relay_push", map[string]any{"space_id": space.ID, "to": "bob", "detail": "hi"})
	expect(1, "relay_push")
	var packet struct{ ID string }
	check(json.Unmarshal([]byte(call("alice", "ask_question", map[string]any{"to": "bob", "question": "why?"})), &packet))
	expect(2, "ask_question")
	call("bob", "reply_handoff", map[string]any{"packet_id": packet.ID, "message": "because"})
	expect(3, "reply_handoff")
	call("alice", "send_handoff", map[string]any{"to": "bob", "goal": "take over"})
	expect(4, "send_handoff")
	call("alice", "relay_room_post", map[string]any{"space_id": space.ID, "text": "chatter"})
	call("bob", "relay_sync", map[string]any{"space_id": space.ID})
	expect(4, "room post and sync")
}
