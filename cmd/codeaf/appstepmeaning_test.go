package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// turn.tool says beside its label where a step looks, what it found, what it
// does for the person and what a failure means; the turn's first acting step
// carries the turn's intent.
func TestAppTurnToolSaysWhatAStepMeans(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{})
	a, _ := backend.find(agent.ID)

	began := backend.callBegan(a, agent.ID, 1, session.Event{Kind: session.EventToolBegin, CallID: "c1", Tool: "gmail_search", Args: `{"query":"venue"}`}, "")
	if began.Source == nil || began.Source.Name != "Gmail" || began.Intent != "" {
		t.Fatalf("search began = source %+v intent %q", began.Source, began.Intent)
	}
	found := backend.callEnded(a, agent.ID, 1, session.Event{Kind: session.EventToolEnd, CallID: "c1", Tool: "gmail_search", Output: "2 messages match \"venue\".\n\n…"}, "", "", "", true)
	if found.Found != `2 messages match "venue"` {
		t.Fatalf("found = %q", found.Found)
	}

	send := backend.callBegan(a, agent.ID, 1, session.Event{Kind: session.EventToolBegin, CallID: "c2", Tool: "gmail_send", Args: `{"to":"venue@example.com","subject":"Dates"}`}, "")
	if send.Intent != "Send an email to venue@example.com: Dates" || send.Effect == nil || send.Effect.Kind != session.EffectSend {
		t.Fatalf("send began = intent %q effect %+v", send.Intent, send.Effect)
	}
	backend.callAsked(a, agent.ID, &appLive{conn: &appConn{Conv: &fakeConversation{}, Release: func() {}}, box: appwire.NewOutbox(newAppRecorder())}, "c2", "ask1")
	sent := backend.callEnded(a, agent.ID, 1, session.Event{Kind: session.EventToolEnd, CallID: "c2", Tool: "gmail_send"}, "", "", "", true)
	if sent.Effect == nil || !sent.Effect.Approval {
		t.Fatalf("sent effect = %+v, want approval", sent.Effect)
	}

	again := backend.callBegan(a, agent.ID, 1, session.Event{Kind: session.EventToolBegin, CallID: "c3", Tool: "slack_send", Args: `{"channel":"general"}`}, "")
	if again.Intent != "" {
		t.Fatalf("a second acting step repeats the intent: %q", again.Intent)
	}

	backend.callBegan(a, agent.ID, 1, session.Event{Kind: session.EventToolBegin, CallID: "c4", Tool: "notion_search", Service: "notion", ServiceName: "Notion"}, "")
	failed := backend.callEnded(a, agent.ID, 1, session.Event{Kind: session.EventToolFailed, CallID: "c4", Tool: "notion_search", Output: "Notion is not connected any more: no token."}, "", "", "", false)
	if failed.Failure == nil || failed.Failure.Reason != session.FailureNotConnected || failed.Failure.Fix == nil || failed.Failure.Fix.Connector != "notion" {
		t.Fatalf("failure = %+v", failed.Failure)
	}
	raw, _ := json.Marshal(failed)
	if !strings.Contains(string(raw), `"failure":{"reason":"not_connected","fix":{"action":"connect","connector":"notion","label":"Connect Notion"}}`) {
		t.Fatalf("wire = %s", raw)
	}
}

// A reopened conversation says the same meaning its live rows did.
func TestSavedToolEntriesCarryTheStepsMeaning(t *testing.T) {
	items := []session.DisplayEntry{
		{Role: "user", Text: "make a task to book the venue"},
		{Role: "tool", Tool: "ws_task_create", CallID: "c1", Args: `{"title":"Book the venue"}`,
			Output: `{"said":"Made it","task":{"id":"t9","rev":1,"title":"Book the venue"}}`},
		{Role: "tool", Tool: "ws_tasks", CallID: "c2", Output: `{"tasks":[{"id":"t9","title":"Book the venue"}]}`},
	}
	got := map[string]appwire.Entry{}
	for _, e := range appEntriesOf("a1", items, time.Now(), nil) {
		if e.Kind == appwire.EntryTool {
			got[e.Call] = e
		}
	}
	made := got["c1"].Effect
	if made == nil || made.Kind != session.EffectCreate || made.Target == nil || made.Target.ID != "t9" || made.Undo != "t9" || made.UndoRev != 1 {
		t.Fatalf("saved effect = %+v", made)
	}
	if got["c1"].Intent != "Create a task: Book the venue" || got["c2"].Intent != "" {
		t.Fatalf("saved intent = %q / %q", got["c1"].Intent, got["c2"].Intent)
	}
	if made.Words != "Created a task: Book the venue" {
		t.Fatalf("saved effect words = %q", made.Words)
	}
	if got["c2"].Found != "1 task" {
		t.Fatalf("saved found = %q", got["c2"].Found)
	}
}
