package main

import (
	"reflect"
	"testing"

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
