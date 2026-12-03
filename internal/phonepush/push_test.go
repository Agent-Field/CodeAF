package phonepush

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"golang.org/x/crypto/nacl/secretbox"
)

type sink []Message

func (s *sink) Send(_ context.Context, m Message) error {
	*s = append(*s, m)
	return nil
}

func TestPushEncryptionPoliciesAndRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	var messages sink
	root := t.TempDir()
	store := &Store{Root: root, Sender: &messages}
	limit := 1
	reg := Registration{V: Version, Token: strings.Repeat("aa", 32), Key: []byte(strings.Repeat("k", 32)),
		QuietUntil: now.Add(time.Hour), DailyLimit: &limit, Follow: []string{"job:1"},
		Activities: map[string]string{"job:1": strings.Repeat("bb", 32)}}
	if err := store.Register("phone", reg); err != nil {
		t.Fatal(err)
	}
	decision := phonefeed.Row{ID: "decision/1", Revision: "r1", Kind: "decision", State: "waiting", BlockingCount: 1, Title: "private",
		Choices: []phonefeed.Choice{{ID: "yes", Label: "Yes"}}, Actions: []string{"answer"}}
	chat := phonefeed.Row{ID: "job:1", Revision: "r2", Kind: "job", State: "running"}
	reconcile := func(rows ...phonefeed.Row) {
		t.Helper()
		if err := store.Reconcile(ctx, "phone", rows, now); err != nil {
			t.Fatal(err)
		}
	}
	reconcile(decision, chat)
	if len(messages) != 1 || messages[0].Type != "liveactivity" || messages[0].Token != reg.Activities["job:1"] {
		t.Fatalf("expected only an activity update in Quiet, got %d messages", len(messages))
	}
	now = now.Add(time.Hour)
	reconcile(decision, chat)
	store = &Store{Root: root, Sender: &messages}
	reconcile(decision, chat)
	if len(messages) != 2 || messages[1].Type != "alert" {
		t.Fatalf("expected one alert after Quiet, got %d total messages", len(messages))
	}
	open := func(m Message) Event {
		t.Helper()
		if strings.Contains(string(m.Payload), "private") {
			t.Fatal("decision title leaked to APNs")
		}
		var payload struct{ Sealed []byte }
		if err := json.Unmarshal(m.Payload, &payload); err != nil || len(payload.Sealed) < 24 {
			t.Fatalf("bad payload: %s", m.Payload)
		}
		raw, ok := secretbox.Open(nil, payload.Sealed[24:], (*[24]byte)(payload.Sealed), (*[32]byte)(reg.Key))
		var event Event
		if !ok || json.Unmarshal(raw, &event) != nil || event.V != Version || event.ID != m.CollapseID {
			t.Fatalf("could not authenticate event %s", raw)
		}
		return event
	}
	if got := open(messages[1]); got.Kind != "blocking" || got.Row.Choices[0].ID != "yes" {
		t.Fatalf("bad decision: %+v", got)
	}
	chat.Revision, chat.State = "r3", "merged"
	reconcile(chat)
	if len(messages) != 4 || open(messages[2]).Kind != "withdrawn" || !strings.Contains(string(messages[3].Payload), `"event":"end"`) {
		t.Fatalf("expected withdrawal and activity end, got %d", len(messages))
	}
	now = now.Add(24 * time.Hour)
	reconcile(chat)
	reconcile(chat)
	if len(messages) != 5 || open(messages[4]).Kind != "completed" {
		t.Fatalf("daily rollover delivered %d", len(messages))
	}
	if err := store.Revoke("phone"); err != nil {
		t.Fatal(err)
	}
	reconcile(decision)
	if len(messages) != 5 || store.Registered("phone") {
		t.Fatal("revocation did not remove registration")
	}
}

func TestLiveActivityEndsAfterIdleWithAlertsSuppressed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	var messages sink
	root := t.TempDir()
	store := &Store{Root: root, Sender: &messages}
	limit := 1
	token := strings.Repeat("bb", 32)
	reg := Registration{V: Version, Token: strings.Repeat("aa", 32), Key: []byte(strings.Repeat("k", 32)),
		DailyLimit: &limit, Follow: []string{"chat:1"}}
	register := func() {
		t.Helper()
		if err := store.Register("phone", reg); err != nil {
			t.Fatal(err)
		}
	}
	register()
	decision := phonefeed.Row{ID: "decision/1", Revision: "d1", Kind: "decision", State: "waiting",
		BlockingCount: 1, Actions: []string{"answer"}}
	reconcile := func(rows ...phonefeed.Row) {
		t.Helper()
		if err := store.Reconcile(ctx, "phone", append(rows, decision), now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	reconcile()
	if len(messages) != 1 || messages[0].Type != "alert" {
		t.Fatal("expected a blocking alert to exhaust the daily limit")
	}
	messages = nil
	reg.QuietUntil = now.Add(time.Hour)
	reg.Activities = map[string]string{"chat:1": token}
	register()

	chat := phonefeed.Row{ID: "chat:1", Revision: "r1", Kind: "chat", State: "idle"}
	reconcile(chat)
	chat.Revision, chat.State = "r2", "running"
	reconcile(chat)
	reconcile(chat)
	store = &Store{Root: root, Sender: &messages}
	chat.Revision, chat.State = "r3", "idle"
	reconcile(chat)
	reconcile(chat)

	wantEvents := []string{"update", "update", "end"}
	wantLines := []string{"idle", "running", "Ended"}
	if len(messages) != len(wantEvents) {
		t.Fatalf("got %d messages, want two activity updates and one end", len(messages))
	}
	for i, m := range messages {
		var payload struct {
			APS struct {
				Event        string `json:"event"`
				ContentState struct {
					Line string `json:"line"`
				} `json:"content-state"`
			} `json:"aps"`
		}
		if err := json.Unmarshal(m.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if m.Type != "liveactivity" || m.Token != token || payload.APS.Event != wantEvents[i] || payload.APS.ContentState.Line != wantLines[i] {
			t.Fatalf("message %d = %s %s, want activity %s with line %q", i, m.Type, m.Payload, wantEvents[i], wantLines[i])
		}
	}
}
