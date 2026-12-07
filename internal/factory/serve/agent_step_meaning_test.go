package serve

import (
	"context"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

// THE SERVER AGENT'S STEPS SAY WHAT THEY MEAN (hello turn_tool_meaning, also
// in /v1/features): a step the runner reports with its meaning is kept with
// it, so the conversation, live and reopened, carries source, effect (with
// its undo handle) and the turn's intent beside the step's words.
func TestServerAgentStepKeepsItsMeaning(t *testing.T) {
	o := newWSOrg(t)
	_, ws, _, _ := o.orgScene(t)
	var features api.Features
	o.do(t, "santosh", "GET", "/v1/features", -1, nil, 200, &features)
	if !slices.Contains(features.Features, api.FeatureTurnToolMeaning) {
		t.Fatalf("features = %v; want %s", features.Features, api.FeatureTurnToolMeaning)
	}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turn.StepMeant(api.AgentEntryStep, "made the task Book the venue", "ws_task_create", false, api.AgentStepMeaning{
			StepMeaning: session.StepMeaning{
				Source: &session.StepRef{Kind: "project", ID: ws.ID, Name: ws.Name},
				Effect: &session.StepEffect{Kind: session.EffectCreate, Words: "Created a task: Book the venue", Undo: "tk_1", UndoRev: 1},
			},
			Intent: "Create a task: Book the venue",
		})
		turn.Step(api.AgentEntryAgent, "Made it.", "", false)
		return AgentTurnEnd{}, nil
	})
	path := "/v1/workstreams/" + ws.ID
	o.do(t, "santosh", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "Add a task to book the venue."}, 202, nil)
	o.settle()
	var out api.WorkstreamAgent
	o.do(t, "santosh", "GET", path+"/agent", -1, nil, 200, &out)
	i := slices.IndexFunc(out.Entries, func(e api.AgentEntry) bool { return e.Tool == "ws_task_create" })
	if i < 0 {
		t.Fatalf("entries = %+v", out.Entries)
	}
	step := out.Entries[i]
	if step.Effect == nil || step.Effect.Undo != "tk_1" || step.Effect.UndoRev != 1 || step.Source == nil || step.Source.ID != ws.ID ||
		step.Intent != "Create a task: Book the venue" || step.Text != "made the task Book the venue" {
		t.Fatalf("step = %+v; want its meaning kept", step)
	}
}
