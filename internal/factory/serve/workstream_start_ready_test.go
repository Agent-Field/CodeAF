package serve

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// readyLine is one task of a StartReadyResult as "title" or "title:reason",
// with ":queued" for a start that waits for its place.
func readyLines(tasks []api.ReadyTask) []string {
	out := []string{}
	for _, t := range tasks {
		line := t.Title
		if t.Reason != "" {
			line += ":" + t.Reason
		}
		if t.Queued {
			line += ":queued"
		}
		out = append(out, line)
	}
	return out
}

// START WHAT'S READY ACROSS PROJECTS IN ONE CALL (E8). For "mine", every
// ready agent task the caller owns starts, in every project they can edit,
// under the run limits (the fourth in a project waits for its place); the
// rest is named with why: it waits on unfinished work, a person does it, its
// plan was stopped. A dry run answers the same lists and starts nothing.
// Someone else's task is not in the caller's scope.
func TestStartWhatsReadyStartsTheCallersReadyTasksAcrossProjects(t *testing.T) {
	o, path := taskOrg(t, "edit")
	finish := heldRunner(o, t)
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	planOf(o, t, path, "Outline", "Draft", "Publish")
	for _, title := range []string{"Lone 1", "Lone 2", "Lone 3"} {
		o.task(t, "santosh", path, api.TaskCreate{Title: title, DoneBy: afi})
	}
	o.task(t, "santosh", path, api.TaskCreate{Title: "Sign the contract", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	o.task(t, "abir", path, api.TaskCreate{Title: "Abir's own", DoneBy: afi})

	o.now = o.now.Add(time.Second) // Billing is the newer project.
	billing := o.create(t, "santosh", api.WorkstreamNew{Name: "Billing"})
	bpath := "/v1/workstreams/" + billing.ID
	o.task(t, "santosh", bpath, api.TaskCreate{Title: "Invoice", DoneBy: afi})
	held := o.task(t, "santosh", bpath, api.TaskCreate{Title: "Refunds", DoneBy: afi, Group: &factory.TaskGroup{Name: "Refunds", Kind: "batch"}})
	o.do(t, "santosh", "POST", bpath+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: held.Group.ID}, 200, nil)

	wantStarted := []string{"Outline", "Lone 1", "Lone 2", "Lone 3:queued", "Invoice"}
	wantLeft := []string{"Draft:waits_on", "Publish:waits_on", "Sign the contract:person", "Refunds:plan_stopped"}

	var dry api.StartReadyResult
	o.do(t, "santosh", "POST", "/v1/tasks/start_ready", -1, api.StartReady{Scope: api.StartReadyMine, DryRun: true}, 200, &dry)
	if !dry.DryRun || !slices.Equal(readyLines(dry.Started), wantStarted) || !slices.Equal(readyLines(dry.LeftOut), wantLeft) {
		t.Fatalf("dry run started %v, left out %v", readyLines(dry.Started), readyLines(dry.LeftOut))
	}
	if i := slices.IndexFunc(dry.LeftOut, func(r api.ReadyTask) bool { return r.Title == "Draft" }); i < 0 || len(dry.LeftOut[i].WaitsOn) != 1 || !strings.Contains(dry.LeftOut[i].Detail, "Outline") {
		t.Fatalf("Draft's reason does not name what it waits on: %+v", dry.LeftOut)
	}
	for _, tk := range o.tasks(t, "santosh", path) {
		if tk.State != factory.TaskUpNext {
			t.Fatalf("a dry run started %q", tk.Title)
		}
	}

	var real api.StartReadyResult
	o.do(t, "santosh", "POST", "/v1/tasks/start_ready", -1, api.StartReady{Scope: api.StartReadyMine}, 200, &real)
	if real.DryRun || !slices.Equal(readyLines(real.Started), wantStarted) || !slices.Equal(readyLines(real.LeftOut), wantLeft) {
		t.Fatalf("started %v, left out %v", readyLines(real.Started), readyLines(real.LeftOut))
	}
	if q := real.Started[3]; q.Place != 1 {
		t.Fatalf("the queued start reads place %d", q.Place)
	}
	for _, tk := range o.tasks(t, "santosh", path) {
		running := tk.State == factory.TaskRunning
		if want := slices.Contains([]string{"Outline", "Lone 1", "Lone 2", "Lone 3"}, tk.Title); running != want {
			t.Fatalf("%q is %q after Start what's ready", tk.Title, tk.State)
		}
	}
	if got := o.one(t, bpath, held.ID); got.State != factory.TaskUpNext {
		t.Fatalf("a stopped plan's task started: %q", got.State)
	}

	// Started again: nothing new is ready, the running work is not named.
	var again api.StartReadyResult
	o.do(t, "santosh", "POST", "/v1/tasks/start_ready", -1, api.StartReady{Scope: api.StartReadyMine, DryRun: true}, 200, &again)
	if len(again.Started) != 0 || !slices.Equal(readyLines(again.LeftOut), wantLeft) {
		t.Fatalf("a second dry run started %v, left out %v", readyLines(again.Started), readyLines(again.LeftOut))
	}
	o.do(t, "santosh", "POST", "/v1/tasks/start_ready", -1, api.StartReady{Scope: "everyone"}, 422, nil)

	events, err := o.h.config.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if n := countVerbDetail(events, "started tasks", startReadyDetail); n != 2 {
		t.Fatalf("the record has %d project starts from Start what's ready, want 2", n)
	}
	for _, title := range []string{"Outline", "Lone 1", "Lone 2", "Lone 3", "Invoice", "Draft", "Publish"} {
		finish(title)
	}
	o.settle()
}

func countVerbDetail(events []record.Event, verb, detail string) int {
	n := 0
	for _, e := range events {
		if e.Verb == verb && e.Detail == detail {
			n++
		}
	}
	return n
}

// "MINE" TAKES IN THE CALLER'S OWN AGENTS' WORK. abir owns a task that
// santosh's agent does: it is santosh's to start; the same task done by
// abir's agent is not.
func TestStartWhatsReadyTakesInTheCallersOwnAgents(t *testing.T) {
	o, path := taskOrg(t, "edit")
	finish := heldRunner(o, t)
	if _, err := o.st.EditOrgAgents(func(all factory.OrgAgents) error {
		all["ag-copy"] = factory.OrgAgent{ID: "ag-copy", Name: "Copywriter", Owner: "santosh"}
		all["ag-abir"] = factory.OrgAgent{ID: "ag-abir", Name: "Abir's helper", Owner: "abir"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.h.config.WorkstreamAgents = func(factory.OrgWorkstream) []WorkstreamAgent {
		return []WorkstreamAgent{{ID: "ag-copy", Name: "Copywriter"}, {ID: "ag-abir", Name: "Abir's helper"}}
	}
	o.task(t, "abir", path, api.TaskCreate{Title: "Write the copy", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAgent, AgentID: "ag-copy", Name: "Copywriter"}})
	o.task(t, "abir", path, api.TaskCreate{Title: "Abir's research", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAgent, AgentID: "ag-abir", Name: "Abir's helper"}})

	var got api.StartReadyResult
	o.do(t, "santosh", "POST", "/v1/tasks/start_ready", -1, api.StartReady{Scope: api.StartReadyMine}, 200, &got)
	if !slices.Equal(readyLines(got.Started), []string{"Write the copy"}) || len(got.LeftOut) != 0 {
		t.Fatalf("started %v, left out %v", readyLines(got.Started), readyLines(got.LeftOut))
	}
	finish("Write the copy")
	o.settle()
}
