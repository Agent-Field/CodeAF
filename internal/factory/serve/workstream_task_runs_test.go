package serve

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// EVERY RUN OF A TASK IS KEPT (E3). While a run goes, the task's runs read
// it open with what it has done and spent so far and when it last did
// anything; once it ends, it reads how it ended, its steps and what the
// metering says it spent. A plan's runs read the same rows for every task of
// the plan, and anyone who can see the workstream reads them.
func TestATasksRunsAreKeptWithTheirOutcomeStepsAndSpend(t *testing.T) {
	o, path := taskOrg(t, "view")
	finish := heldRunner(o, t)
	plan := planOf(o, t, path, "Outline", "Draft")
	group := plan[0].Group.ID

	o.do(t, "santosh", "POST", path+"/tasks/start_all", -1, api.TasksStartAll{Group: group}, 200, nil)
	// The run reports its first step and spend as it begins.
	runs := o.runsWhen(t, path+"/tasks/"+plan[0].ID+"/runs", func(r []api.TaskRun) bool { return len(r) == 1 && r[0].Steps > 0 })
	if len(runs.Runs) != 1 {
		t.Fatalf("a running task reads %d runs", len(runs.Runs))
	}
	live := runs.Runs[0]
	if live.EndedAt != "" || live.Outcome != "" || live.StartedAt == "" || live.LastActivityAt == "" {
		t.Fatalf("the open run reads %+v", live)
	}
	if live.Steps != 3 || live.USD != 0.25 || live.Doer.Kind != factory.TaskByAfi || live.StartedBy != "santosh" || live.Group != group {
		t.Fatalf("the open run's facts are %+v", live)
	}

	finish("Outline")
	// Draft starts by itself and keeps going, so the test waits on the row.
	runs = o.runsWhen(t, path+"/tasks/"+plan[0].ID+"/runs", func(r []api.TaskRun) bool { return len(r) == 1 && r[0].EndedAt != "" })
	if len(runs.Runs) != 1 {
		t.Fatalf("a finished task reads %d runs", len(runs.Runs))
	}
	done := runs.Runs[0]
	if done.ID != live.ID || done.EndedAt == "" || done.Outcome != factory.TaskDone || done.Steps != 3 || done.USD != 0.62 {
		t.Fatalf("the finished run reads %+v", done)
	}

	// Draft started by itself once Outline was done; stopping the plan ends
	// its run as stopped.
	o.do(t, "santosh", "POST", path+"/tasks/stop_plan", -1, api.TasksStopPlan{Group: group}, 200, nil)
	o.settle()
	var planRuns api.TaskRuns
	o.do(t, "abir", "GET", path+"/tasks/runs?group="+group, -1, nil, 200, &planRuns)
	if len(planRuns.Runs) != 2 || planRuns.Runs[0].Task != plan[1].ID || planRuns.Runs[1].Task != plan[0].ID {
		t.Fatalf("the plan's runs, newest first: %+v", planRuns.Runs)
	}
	if got := planRuns.Runs[0]; got.Outcome != factory.TaskStopped || got.EndedAt == "" {
		t.Fatalf("the stopped run reads %+v", got)
	}
	o.do(t, "abir", "GET", path+"/tasks/runs", -1, nil, 422, nil)
	o.do(t, "mia", "GET", path+"/tasks/"+plan[0].ID+"/runs", -1, nil, 404, nil)
}

// runsWhen reads url's runs as abir until ready says they are, or ten
// seconds pass.
func (o *wsOrg) runsWhen(t *testing.T, url string, ready func([]api.TaskRun) bool) api.TaskRuns {
	t.Helper()
	var runs api.TaskRuns
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		o.do(t, "abir", "GET", url, -1, nil, 200, &runs)
		if ready(runs.Runs) || time.Now().After(deadline) {
			return runs
		}
	}
}

// A RUN WHOSE OWN CLOSE NEVER CAME IS CLOSED BY THE SWEEP, as its task
// settled, once the task has been settled for a moment (a run closing itself
// right then keeps its own facts).
func TestTheSweepClosesARunWhoseTaskSettledWithoutIt(t *testing.T) {
	o, path := taskOrg(t, "view")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Outline", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	if err := o.st.OpenTaskRunRecord(factory.TaskRunRecord{ID: "turn_cut", WS: ws, Task: task.ID, Doer: task.DoneBy,
		StartedBy: "santosh", StartedAt: o.now.Add(-time.Minute).UTC().Format(factory.RunTimeLayout)}); err != nil {
		t.Fatal(err)
	}
	o.h.sweepTaskRuns()
	if runs := o.runsWhen(t, path+"/tasks/"+task.ID+"/runs", func([]api.TaskRun) bool { return true }); runs.Runs[0].EndedAt != "" {
		t.Fatalf("the sweep closed a run whose task changed just now: %+v", runs.Runs[0])
	}
	o.now = o.now.Add(time.Minute)
	o.h.sweepTaskRuns()
	runs := o.runsWhen(t, path+"/tasks/"+task.ID+"/runs", func([]api.TaskRun) bool { return true })
	if r := runs.Runs[0]; r.EndedAt == "" || r.Outcome != factory.TaskUpNext {
		t.Fatalf("the sweep left the run %+v", r)
	}
}
