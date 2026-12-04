package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A turn.tool row says its step in plain words, in the tense of where the call
// is: running while it runs, past once it ended well, and plainly failed when
// it did not. The connector's display name said at the start is kept for the end.
func TestAppTurnToolSaysItsStepInPlainWords(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{})
	a, _ := backend.find(agent.ID)
	for _, c := range []struct {
		call, tool, service, serviceName string
		ok                               bool
		running, ended                   string
	}{
		{"c1", "gmail_search", "google", "Google", true, "Checking Gmail", "Checked Gmail"},
		{"c2", "notion_search", "notion", "Notion", false, "Checking Notion", "Couldn't check Notion"},
		{"c3", "ws_order_create", "", "", true, "Drafting an automation", "Drafted an automation"},
		{"c4", "frobnicate_v2", "", "", true, "Working on a step", "Finished a step"},
	} {
		began := backend.callBegan(a, agent.ID, 1, session.Event{Kind: session.EventToolBegin, CallID: c.call, Tool: c.tool, Service: c.service, ServiceName: c.serviceName}, "")
		if began.Label != c.running {
			t.Errorf("%s running label = %q, want %q", c.tool, began.Label, c.running)
		}
		kind := session.EventToolEnd
		if !c.ok {
			kind = session.EventToolFailed
		}
		ended := backend.callEnded(a, agent.ID, 1, session.Event{Kind: kind, CallID: c.call, Tool: c.tool}, "", "", "", c.ok)
		if ended.Phase != appwire.PhaseEnd || ended.Label != c.ended {
			t.Errorf("%s ended label = %q (phase %s), want %q", c.tool, ended.Label, ended.Phase, c.ended)
		}
	}
}
