package serve

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A TASK IS HANDED TO A NEW FACTORY JOB: a job made with from_task in the
// task's workstream takes the task's place. The job's task keeps the task's
// owner, waits and heading and its whole thread, says it was handed, and what
// waited on the task waits on the job. A task that is running is refused
// before any job is made, and nobody who cannot change who does a task may
// hand it.
func TestATaskIsHandedToANewFactoryJob(t *testing.T) {
	sc := newOrgRepoScene(t)
	sc.turnOn(t, "acme/api")
	task := func(body factory.TaskCreate) factory.WorkstreamTask {
		t.Helper()
		w := sc.do("POST", "/v1/workstreams/"+sc.ws.ID+"/tasks", sc.abir, body, "")
		var made factory.WorkstreamTask
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &made) != nil {
			t.Fatalf("task = %d %s", w.Code, w.Body)
		}
		return made
	}
	group := &factory.TaskGroup{ID: "grp_retries", Name: "Retries"}
	mine := &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}
	first := task(factory.TaskCreate{Title: "Retry deliveries", Request: "Back off and retry", Owner: mine, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}, Group: group})
	second := task(factory.TaskCreate{Title: "Announce retries", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}, WaitingOn: []string{first.ID}})
	note := api.TaskComment{TaskNote: factory.TaskNote{Kind: factory.TaskEventComment, Text: "Mind the rate limit"}}
	if w := sc.do("POST", "/v1/workstreams/"+sc.ws.ID+"/tasks/"+first.ID+"/comment", sc.abir, note, ""); w.Code/100 != 2 {
		t.Fatalf("comment = %d %s", w.Code, w.Body)
	}
	jobs := func() int {
		items, err := sc.st.List()
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}
	before := jobs()
	body := api.NewJob{Repo: "acme/api", Title: first.Title, Text: first.Request, Workstream: sc.ws.ID, FromTask: first.ID}
	if w := sc.do("POST", "/v1/jobs", sc.kim, body, ""); w.Code != 403 && w.Code != 404 {
		t.Fatalf("a viewer handed a task = %d %s", w.Code, w.Body)
	}
	if jobs() != before {
		t.Fatal("a refused hand-over made a job")
	}
	w := sc.do("POST", "/v1/jobs", sc.abir, body, "")
	var made struct {
		ID int `json:"id"`
	}
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &made) != nil {
		t.Fatalf("job from task = %d %s", w.Code, w.Body)
	}
	var list api.WorkstreamTasks
	if w := sc.do("GET", "/v1/workstreams/"+sc.ws.ID+"/tasks", sc.abir, nil, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatalf("tasks = %d %s", w.Code, w.Body)
	}
	jobTask := factory.JobTaskID(made.ID)
	var job, waiter *factory.WorkstreamTask
	for i := range list.Tasks {
		switch list.Tasks[i].ID {
		case first.ID:
			t.Fatal("the handed task is still listed beside its job")
		case jobTask:
			job = &list.Tasks[i]
		case second.ID:
			waiter = &list.Tasks[i]
		}
	}
	if job == nil || job.DoneBy.Kind != factory.TaskByFactory || job.DoneBy.Job != made.ID || job.Owner.ID != first.Owner.ID || job.Owner.Kind != first.Owner.Kind || job.Group == nil || job.Group.ID != group.ID {
		t.Fatalf("job task = %+v", job)
	}
	if waiter == nil || !slices.Equal(waiter.WaitingOn, []string{jobTask}) {
		t.Fatalf("waiter = %+v", waiter)
	}
	var thread api.WorkstreamTaskEvents
	if w := sc.do("GET", "/v1/workstreams/"+sc.ws.ID+"/tasks/"+jobTask+"/events", sc.abir, nil, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &thread) != nil {
		t.Fatalf("thread = %d %s", w.Code, w.Body)
	}
	handed := slices.ContainsFunc(thread.Events, func(e factory.WorkstreamTaskEvent) bool { return e.Kind == factory.TaskEventHanded })
	kept := slices.ContainsFunc(thread.Events, func(e factory.WorkstreamTaskEvent) bool { return e.Text == "Mind the rate limit" })
	if !handed || !kept {
		t.Fatalf("thread = %+v", thread.Events)
	}

	// A person task is ticked when done and never runs, so the task that is running has Afi as its doer. A
	// task made running is started by the same write, so the server needs a runner and a key to start it
	// with; the runner holds the run open until the test ends.
	release := make(chan struct{})
	defer close(release)
	sc.h.config.WorkstreamAgent = func(ctx context.Context, _ AgentTurn) (AgentTurnEnd, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	}
	if w := sc.do("PUT", "/v1/org/keys/openrouter", sc.santosh, api.OrgKeyPut{Key: testOrgKey}, ""); w.Code != 200 {
		t.Fatalf("org key = %d %s", w.Code, w.Body)
	}
	server := "server"
	if w := sc.do("PATCH", "/v1/settings", sc.santosh, api.PatchFactorySettings{AgentRunner: &server}, ""); w.Code != 200 {
		t.Fatalf("settings = %d %s", w.Code, w.Body)
	}
	running := task(factory.TaskCreate{Title: "Running now", Owner: mine, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, State: factory.TaskRunning})
	before = jobs()
	busy := api.NewJob{Repo: "acme/api", Title: running.Title, Workstream: sc.ws.ID, FromTask: running.ID}
	if w := sc.do("POST", "/v1/jobs", sc.abir, busy, ""); w.Code != 409 {
		t.Fatalf("a running task handed = %d %s", w.Code, w.Body)
	}
	if jobs() != before {
		t.Fatal("a refused hand-over made a job")
	}
}
