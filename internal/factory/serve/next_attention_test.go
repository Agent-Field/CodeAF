package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestNextAttentionShowsOnlyTheViewersAsk(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick a direction", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev,
		map[string]any{"ask": factory.TaskAsk{Title: "Proceed?"}}, 200, nil)
	var owner, member struct {
		Next *struct {
			WorkID string `json:"work_id"`
		}
	}
	o.do(t, "santosh", "GET", path+"/next-attention", -1, nil, 200, &owner)
	o.do(t, "abir", "GET", path+"/next-attention", -1, nil, 200, &member)
	if owner.Next == nil || owner.Next.WorkID != task.ID || member.Next != nil {
		t.Fatalf("owner = %+v, member = %+v", owner.Next, member.Next)
	}
}

func TestJobNextGateUsesVisibleComparableHistory(t *testing.T) {
	o := jobOrg(t)
	ws, hidden, _, _ := o.orgScene(t)
	now := time.Now().UTC()
	o.h.config.Now = func() time.Time { return now }
	add := func(space string, prior time.Duration) factory.Item {
		t.Helper()
		steps := []factory.Phase{
			{Name: "code", Kind: factory.StageChat, State: factory.PhaseRunning, Started: now.Add(-time.Minute)},
			{Name: "verify", Kind: factory.StageGate, State: factory.PhasePending},
		}
		state := factory.StateRunning
		if prior > 0 {
			steps[0].Started = now.Add(-time.Hour)
			steps[0].At = steps[0].Started.Add(prior)
			steps[0].State = factory.PhaseDone
			steps[1].Started = steps[0].At
			steps[1].State = factory.PhaseDone
			state = factory.StateShipped
		}
		it, err := o.st.Create(factory.Item{Title: "Job", Repo: "acme/api", State: state, Assignee: "abir", PolicyGroup: space,
			Stages: []factory.Stage{{Name: "code", Kind: factory.StageChat, On: true}, {Name: "verify", Kind: factory.StageGate, Pass: factory.PassPerson, On: true}},
			Stream: &factory.Stream{Cur: 0, Phases: steps}})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	it := add(ws.ID, 0)
	url := "/v1/workstreams/" + ws.ID + "/jobs/" + itoa(it.ID) + "/next-gate"
	add(ws.ID, 2*time.Minute)
	add(ws.ID, 3*time.Minute)
	add(hidden.ID, 30*time.Minute)
	var out api.AttentionResult
	o.do(t, "abir", "GET", url, -1, nil, 200, &out)
	if out.Next == nil || out.Next.Gate != "verify" || out.Next.Observations != 2 || out.Next.Earliest != nil {
		t.Fatalf("insufficient observations: %+v", out.Next)
	}
	add(ws.ID, 4*time.Minute)
	o.do(t, "abir", "GET", url, -1, nil, 200, &out)
	if out.Next == nil || out.Next.Earliest == nil || out.Next.Latest == nil ||
		out.Next.Observations != 3 || !out.Next.Earliest.Equal(now.Add(time.Minute)) || !out.Next.Latest.Equal(now.Add(3*time.Minute)) {
		t.Fatalf("estimate = %+v", out.Next)
	}
	out = api.AttentionResult{}
	o.do(t, "santosh", "GET", url, -1, nil, 200, &out)
	if out.Next != nil {
		t.Fatalf("another viewer received gate for Abir: %+v", out.Next)
	}
}
