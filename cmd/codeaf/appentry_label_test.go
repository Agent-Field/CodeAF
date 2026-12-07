package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A step read back from the record is said in the words its live row ended
// with, so a reopened chat shows what the person saw.
func TestSavedToolEntriesCarryTheStepsLabel(t *testing.T) {
	items := []session.DisplayEntry{
		{Role: "user", Text: "watch for the venue's reply"},
		{Role: "tool", Tool: "bash", CallID: "c1", Args: `{"command":"ls"}`},
		{Role: "tool", Tool: "ws_remind", CallID: "c2", Args: `{"say":"they replied","when":{"every":"1h"},"look":{"command":"ls","condition":"a reply"}}`},
		{Role: "tool", Tool: "ws_remind", CallID: "c3", Args: `{"say":"call"}`, ToolResult: session.ToolResultRefused},
	}
	got := map[string]string{}
	for _, e := range appEntriesOf("a1", items, time.Now(), nil) {
		if e.Kind == appwire.EntryTool {
			got[e.Call] = e.Label
		}
	}
	want := map[string]string{"c1": "Ran a command", "c2": "Set up a watch", "c3": "Couldn't set up a reminder"}
	for call, label := range want {
		if got[call] != label {
			t.Errorf("label of %s = %q, want %q", call, got[call], label)
		}
	}
}
