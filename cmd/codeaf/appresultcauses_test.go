package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afiresult"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A finished connector call names the source items it acted on; a failed
// call names none, because nothing was done.
func TestTurnToolEndCarriesTheCausesItActedOn(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{
		{Kind: session.EventToolBegin, CallID: "archive", Tool: "gmail_batch_modify", Args: `{"message_ids":["18c2a","18c2b"]}`},
		{Kind: session.EventToolEnd, CallID: "archive", Tool: "gmail_batch_modify", Args: `{"message_ids":["18c2a","18c2b"]}`, ToolInvoked: true},
		{Kind: session.EventToolBegin, CallID: "failed", Tool: "gmail_batch_modify", Args: `{"message_id":"18c2c"}`},
		{Kind: session.EventToolFailed, CallID: "failed", Tool: "gmail_batch_modify", Args: `{"message_id":"18c2c"}`, Text: "denied"},
	}}
	backend, rec, agent := workBackend(t, conv)
	if _, err := backend.Send(agent.ID, "tidy my inbox", ""); err != nil {
		t.Fatal(err)
	}
	done := toolRow(rec, t, func(row appwire.TurnTool) bool { return row.Call == "archive" && row.Phase == appwire.PhaseEnd })
	if want := []string{"mail:18c2a", "mail:18c2b"}; !reflect.DeepEqual(done.Causes, want) {
		t.Fatalf("causes = %#v, want %#v", done.Causes, want)
	}
	failed := toolRow(rec, t, func(row appwire.TurnTool) bool { return row.Call == "failed" && row.Phase == appwire.PhaseEnd })
	if failed.Causes != nil {
		t.Fatalf("failed call causes = %#v", failed.Causes)
	}
}

// An Afi reply's cause markers never reach the desk: the streamed words skip
// them, and the reply entry carries clean text with anchors where each caused
// sentence ends.
func TestAfiReplyCarriesAnchorsAndNeverShowsAMarker(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{
		{Kind: session.EventTextDelta, Text: "I filed 4 tasks in Expenses. [[ca"},
		{Kind: session.EventTextDelta, Text: "use: mail:18c2a]] Lunch moved [x]. [[cause: calendar:ev1]]"},
		{Kind: session.EventAssistantDone},
	}}
	backend, rec, agent := workBackend(t, conv)
	if _, err := backend.Send(agent.ID, "what did you do?", ""); err != nil {
		t.Fatal(err)
	}
	i := rec.waitFor(t, 3*time.Second, func(event string, data any) bool {
		added, ok := data.(appwire.EntryAdded)
		return ok && added.Entry.Kind == appwire.EntryAnswer
	})
	rec.mu.Lock()
	added := rec.data[i].(appwire.EntryAdded)
	var streamed strings.Builder
	for _, data := range rec.data[:i] {
		if delta, ok := data.(appwire.TurnDelta); ok && delta.Kind == appwire.DeltaText {
			streamed.WriteString(delta.Text)
		}
	}
	rec.mu.Unlock()
	if strings.Contains(streamed.String(), "[[") || !strings.Contains(streamed.String(), "Lunch moved [x].") {
		t.Fatalf("streamed words = %q", streamed.String())
	}
	want := "I filed 4 tasks in Expenses. Lunch moved [x]."
	anchors := []afiresult.Anchor{{At: 28, Causes: []string{"mail:18c2a"}}, {At: 45, Causes: []string{"calendar:ev1"}}}
	if added.Entry.Text != want || !reflect.DeepEqual(added.Entry.Anchors, anchors) {
		t.Fatalf("entry = %q %#v", added.Entry.Text, added.Entry.Anchors)
	}
}

// A saved reply reads back the same way: clean text and its anchors.
func TestSavedAfiReplyCarriesAnchors(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC).Format(time.RFC3339)
	journal := `{"type":"session","version":1,"id":"a","cwd":"/work"}` + "\n"
	journal += fmt.Sprintf(`{"type":"message","role":"user","content":"Brief me","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"assistant","content":"Archived 2 newsletters. [[cause: mail:a, mail:b]]","timestamp":%q}`+"\n", at)
	page, _, err := appEntryPage("a", session.ReadTranscriptBytes([]byte(journal)), time.Time{}, nil, "", 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range page {
		if row.Kind != appwire.EntryAnswer {
			continue
		}
		want := []afiresult.Anchor{{At: 23, Causes: []string{"mail:a", "mail:b"}}}
		if row.Text != "Archived 2 newsletters." || !reflect.DeepEqual(row.Anchors, want) {
			t.Fatalf("saved answer = %q %#v", row.Text, row.Anchors)
		}
		return
	}
	t.Fatalf("no answer in %+v", page)
}
