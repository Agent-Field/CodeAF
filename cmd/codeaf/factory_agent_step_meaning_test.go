package main

import (
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/session"
)

// THE SERVER AGENT'S TOOL STEPS ARE REPORTED WITH THEIR MEANING, read from
// each call's own tool, arguments and answer by the engine's fixed rules
// (session.ToolStepMeaning), as the desktop's own rows are: a creation names
// its undo handle, a looking step what it found, and only the turn's first
// acting step carries the turn's intent.
func TestServerAgentStepsCarryTheirMeaning(t *testing.T) {
	type got struct {
		tool    string
		failed  bool
		meaning api.AgentStepMeaning
	}
	var steps []got
	turn := serve.AgentTurn{
		Step: func(kind, text, tool string, failed bool) {
			if kind == api.AgentEntryStep {
				t.Errorf("step %s reported without its meaning", tool)
			}
		},
		StepMeant: func(kind, text, tool string, failed bool, m api.AgentStepMeaning) {
			steps = append(steps, got{tool, failed, m})
		},
	}
	events := make(chan session.Event, 8)
	for _, e := range []session.Event{
		{Kind: session.EventToolBegin, Tool: "ws_tasks", Args: `{}`},
		{Kind: session.EventToolEnd, Tool: "ws_tasks", Args: `{}`, Output: `{"tasks":[{"id":"tk_0","title":"Draft the menu"}]}`},
		{Kind: session.EventToolBegin, Tool: "ws_task_create", Args: `{"title":"Book the venue"}`},
		{Kind: session.EventToolEnd, Tool: "ws_task_create", Args: `{"title":"Book the venue"}`, Output: `{"task":{"id":"tk_1","rev":1,"title":"Book the venue"}}`},
		{Kind: session.EventToolBegin, Tool: "ws_task_create", Args: `{"title":"Call the caterer"}`},
		{Kind: session.EventToolFailed, Tool: "ws_task_create", Args: `{"title":"Call the caterer"}`, Output: `task not found`},
	} {
		events <- e
	}
	close(events)
	if err := factoryAgentConsume(events, turn, false); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 {
		t.Fatalf("steps = %+v", steps)
	}
	look, made, failed := steps[0], steps[1], steps[2]
	if look.meaning.Found == "" || look.meaning.Effect != nil || look.meaning.Intent != "" {
		t.Fatalf("looking step = %+v", look)
	}
	if e := made.meaning.Effect; e == nil || e.Kind != session.EffectCreate || e.Undo != "tk_1" || e.UndoRev != 1 || e.Words == "" {
		t.Fatalf("creating step = %+v", made)
	}
	if made.meaning.Intent == "" {
		t.Fatalf("the turn's first acting step has no intent: %+v", made)
	}
	if !failed.failed || failed.meaning.Effect != nil || failed.meaning.Failure == nil || failed.meaning.Intent != "" {
		t.Fatalf("failed step = %+v", failed)
	}
}

// THE DESK RECEIVES THE MEANING, LIVE AND SAVED: the bridge's org agent line
// carries what the server's line carries, whether it arrives as an event
// (orgAgentEntryOf) or in a saved page the server answered.
func TestOrgAgentLineCarriesItsMeaningToTheDesk(t *testing.T) {
	meaning := api.AgentStepMeaning{
		StepMeaning: session.StepMeaning{Effect: &session.StepEffect{Kind: session.EffectCreate, Words: "Created a task: Book the venue", Undo: "tk_1", UndoRev: 1}},
		Intent:      "Create a task: Book the venue",
	}
	server := api.AgentEntry{Seq: 3, Kind: api.AgentEntryStep, Text: "made the task Book the venue", Tool: "ws_task_create", Turn: "turn_1", AgentStepMeaning: meaning}
	live := orgAgentEntryOf(server)
	if live.Effect == nil || live.Effect.Undo != "tk_1" || live.Intent != meaning.Intent {
		t.Fatalf("live line = %+v", live)
	}
	raw, err := json.Marshal(api.WorkstreamAgent{Entries: []api.AgentEntry{server}})
	if err != nil {
		t.Fatal(err)
	}
	var saved appwire.OrgWorkstreamAgent
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Entries) != 1 || saved.Entries[0].Effect == nil || saved.Entries[0].Effect.UndoRev != 1 || saved.Entries[0].Intent != meaning.Intent {
		t.Fatalf("saved line = %+v", saved.Entries)
	}
}

// As on the desktop's rows, the turn's intent rides its first acting call
// whatever came of it, and a call through a connected account names that
// account, which its begin said.
func TestServerAgentFailedFirstActKeepsTheIntent(t *testing.T) {
	var steps []api.AgentStepMeaning
	turn := serve.AgentTurn{Step: func(string, string, string, bool) {},
		StepMeant: func(_, _, _ string, _ bool, m api.AgentStepMeaning) { steps = append(steps, m) }}
	events := make(chan session.Event, 4)
	for _, e := range []session.Event{
		{Kind: session.EventToolBegin, CallID: "c1", Tool: "gmail_send", Service: "google", ServiceName: "Gmail", Args: `{"to":"venue@example.com","subject":"Dates"}`},
		{Kind: session.EventToolFailed, CallID: "c1", Tool: "gmail_send", Args: `{"to":"venue@example.com","subject":"Dates"}`, Output: `not connected`, Refused: true, HarnessMade: true},
	} {
		events <- e
	}
	close(events)
	if err := factoryAgentConsume(events, turn, false); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].Intent == "" || steps[0].Effect != nil || steps[0].Failure == nil ||
		steps[0].Source == nil || steps[0].Source.Name != "Gmail" {
		t.Fatalf("steps = %+v", steps)
	}
}
