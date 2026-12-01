package serve

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestAfiTaskPolicyIsPrivateRevisionedAndEnforced(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	path := "/v1/workstreams/" + ws.ID + "/agent/permissions/task_edits"
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "never"}, 200, nil)
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "do_it"}, 412, nil)
	var other struct{ Mode string }
	o.do(t, "abir", "GET", path, -1, nil, 200, &other)
	if other.Mode != "do_it" {
		t.Fatalf("another viewer inherited Mia's policy: %+v", other)
	}
	result := make(chan error, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_create", json.RawMessage(`{"title":"Blocked","request":"Draft a checklist","goal":"Document a release","deliverable":"A checklist","acceptance":["Lists the checks","Uses plain words"]}`))
		result <- err
		return AgentTurnEnd{}, nil
	})
	o.do(t, "mia", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1, api.AgentMessageNew{Text: "Make a task."}, 202, nil)
	o.settle()
	if err := <-result; err == nil || err.Error() != "Afi's task editing permission is Never" {
		t.Fatalf("tool result = %v", err)
	}
}

func TestAfiPreferencesAreRevisionedAndReachThePrivateTurn(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	base := "/v1/workstreams/" + ws.ID + "/agent"
	body := api.AfiPreferencesSet{Tone: "warm", BriefLength: "short"}
	var saved api.AfiPreferences
	o.do(t, "mia", "PUT", base+"/preferences", -1, body, 428, nil)
	o.do(t, "mia", "PUT", base+"/preferences", 0, body, 200, &saved)
	o.do(t, "mia", "PUT", base+"/preferences", 0, body, 412, nil)
	if saved.Rev != 1 || saved.AfiPreferencesSet != body {
		t.Fatalf("saved = %+v", saved)
	}
	var other api.AfiPreferences
	o.do(t, "abir", "GET", base+"/preferences", -1, nil, 200, &other)
	if other != (api.AfiPreferences{}) {
		t.Fatalf("another viewer's preferences = %+v", other)
	}
	got := make(chan api.AfiPreferencesSet, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		got <- turn.Preferences
		return AgentTurnEnd{}, nil
	})
	o.do(t, "mia", "POST", base+"/messages", -1, api.AgentMessageNew{Text: "How is work going?"}, 202, nil)
	o.settle()
	if want := <-got; want != body {
		t.Fatalf("turn preferences = %+v", want)
	}
}

func TestAfiSpendPolicyBlocksUnapprovedPrivateTurns(t *testing.T) {
	o := newWSOrg(t)
	ws, _, _, _ := o.orgScene(t)
	calls := make(chan struct{}, 1)
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) {
		calls <- struct{}{}
		return AgentTurnEnd{}, nil
	})
	base := "/v1/workstreams/" + ws.ID + "/agent"
	message := api.AgentMessageNew{Text: "Check the plan"}
	path := base + "/permissions/spend"
	var p api.AfiPermission
	o.do(t, "mia", "PUT", path, 0, map[string]string{"mode": "never"}, 200, &p)
	if p.Effective || p.EffectiveSpendCapUSD == nil || *p.EffectiveSpendCapUSD != 0 {
		t.Fatalf("policy = %+v", p)
	}
	o.do(t, "mia", "POST", base+"/messages", -1, message, 403, nil)
	o.do(t, "mia", "PUT", path, p.Rev, map[string]string{"mode": "ask"}, 200, &p)
	o.do(t, "mia", "POST", base+"/messages", -1, message, 409, nil)
	o.settle()
	if len(calls) != 0 {
		t.Fatal("a blocked private turn called the model")
	}
	o.do(t, "mia", "PUT", path, p.Rev, map[string]string{"mode": "do_it"}, 200, &p)
	o.do(t, "mia", "POST", base+"/messages", -1, message, 202, nil)
	o.settle()
	if len(calls) != 1 {
		t.Fatal("existing unquoted route was unavailable under its default policy")
	}
}
