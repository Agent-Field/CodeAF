package serve

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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

func TestNextAttentionLearnsFromRealTaskRunAsks(t *testing.T) {
	o, path := taskOrg(t, "edit")
	now := time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)
	o.h.config.Now = func() time.Time { return now }
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	running := func(owner string, age time.Duration) factory.WorkstreamTask {
		t.Helper()
		task := o.task(t, owner, path, api.TaskCreate{Title: "Draft the release note", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
		prev := task.Rev
		task.State, task.Rev = factory.TaskRunning, prev+1
		err := o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
			if err := tw.Put(task, prev); err != nil {
				return err
			}
			at := now.Add(-age).Format(time.RFC3339Nano)
			return tw.PutRun(store.TaskRun{WS: ws, Task: task.ID, Owner: "fixture", Starter: owner, Started: at, Beat: at})
		})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	observe := func(owner string, elapsed time.Duration) {
		t.Helper()
		task := running(owner, elapsed)
		d := &agentDoor{h: o.h, id: ws, asker: owner, runTask: task.ID}
		_, err := d.call(t.Context(), o.h.patchWorkstreamTask, "PATCH", path, map[string]string{"tid": task.ID},
			map[string]any{"ask": factory.TaskAsk{Title: "Which version?"}}, task.Rev)
		if err != nil {
			t.Fatal(err)
		}
		// Remove the open Ask from attention without deleting its sample.
		fresh := o.one(t, path, task.ID)
		err = o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
			prev := fresh.Rev
			fresh.Rev, fresh.State, fresh.Ask = prev+1, factory.TaskDone, nil
			return tw.Put(fresh, prev)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	observe("santosh", 2*time.Minute)
	observe("santosh", 3*time.Minute)
	observe("abir", 30*time.Minute)
	active := running("santosh", time.Minute)
	var out api.AttentionResult
	o.do(t, "santosh", "GET", path+"/next-attention", -1, nil, 200, &out)
	if out.Next == nil || out.Next.WorkID != active.ID || out.Next.Observations != 2 ||
		out.Next.Earliest != nil || out.Next.EstimateReason != insufficientAttentionHistory {
		t.Fatalf("insufficient task history = %+v", out.Next)
	}
	observe("santosh", 4*time.Minute)
	out = api.AttentionResult{}
	o.do(t, "santosh", "GET", path+"/next-attention", -1, nil, 200, &out)
	if out.Next == nil || out.Next.Observations != 3 || out.Next.EstimateReason != "" ||
		out.Next.Earliest == nil || !out.Next.Earliest.Equal(now.Add(time.Minute)) ||
		out.Next.Latest == nil || !out.Next.Latest.Equal(now.Add(3*time.Minute)) {
		t.Fatalf("task estimate = %+v", out.Next)
	}
}

func TestNextAttentionKeepsLegacyJobsAndExplicitMembership(t *testing.T) {
	o, path := taskOrg(t, "edit")
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	other := o.create(t, "santosh", api.WorkstreamNew{Name: "Another project"}).ID
	job := func(group string) int {
		t.Helper()
		item, err := o.st.Create(factory.Item{Title: "Job", PolicyGroup: group, Repo: "acme/api", State: factory.StateRunning, Assignee: "santosh",
			Stages: []factory.Stage{{Name: "code", Kind: factory.StageChat, On: true}, {Name: "verify", Kind: factory.StageGate, Pass: factory.PassPerson, On: true}},
			Stream: &factory.Stream{Cur: 0, Phases: []factory.Phase{
				{Name: "code", Kind: factory.StageChat, State: factory.PhaseRunning, Started: o.now},
				{Name: "verify", Kind: factory.StageGate, State: factory.PhasePending},
			}}})
		if err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	moved := job(ws)
	legacy := job(ws)
	for range 25 {
		job(other)
	}
	if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		project := all[other]
		project.Jobs = append(project.Jobs, moved)
		all[other] = project
		return []string{other}, nil
	}); err != nil {
		t.Fatal(err)
	}
	var first, exact api.AttentionResult
	o.do(t, "santosh", "GET", path+"/next-attention", -1, nil, 200, &first)
	o.do(t, "santosh", "GET", path+"/jobs/"+itoa(legacy)+"/next-gate", -1, nil, 200, &exact)
	if first.Next == nil || exact.Next == nil || first.Next.JobID != legacy || first.Next.Gate != "verify" || *first.Next != *exact.Next {
		t.Fatalf("legacy job: attention=%+v, exact=%+v", first.Next, exact.Next)
	}
	o.do(t, "santosh", "GET", path+"/jobs/"+itoa(moved)+"/next-gate", -1, nil, 404, nil)
}
