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
	if len(messages) != 0 {
		t.Fatalf("quiet emitted %d messages", len(messages))
	}
	now = now.Add(time.Hour)
	reconcile(decision, chat)
	store = &Store{Root: root, Sender: &messages}
	reconcile(decision, chat)
	if len(messages) != 2 || messages[1].Type != "liveactivity" || messages[1].Token != reg.Activities["job:1"] {
		t.Fatalf("expected one alert and one activity update, got %d", len(messages))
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
	if got := open(messages[0]); got.Kind != "blocking" || got.Row.Choices[0].ID != "yes" {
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
