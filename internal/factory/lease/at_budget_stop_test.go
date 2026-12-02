package lease_test

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

func stopAtBudget(t *testing.T, f *fixture) {
	t.Helper()
	if _, err := f.store.ChangeHouseRules(factory.RulesChange{}, func(h *factory.HouseRules) error {
		h.AtBudget = factory.AtBudgetStop
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// stoppedAtBudget checks a job the rule stopped: back in Backlog as a
// person's stop, no cap question, and its log says the rule stopped it.
func stoppedAtBudget(t *testing.T, f *fixture, id int) {
	t.Helper()
	it, err := f.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if it.QKind == "cap" || it.Asking != nil || it.State != factory.StateNew || !factory.StoppedByPerson(it) {
		t.Fatalf("state %q kind %q asking %+v stopped %v", it.State, it.QKind, it.Asking, factory.StoppedByPerson(it))
	}
	found := false
	for _, l := range it.Stream.Log {
		found = found || l.Text == run.AtBudgetStopLine(it)
	}
	if !found {
		t.Fatalf("log %+v", it.Stream.Log)
	}
}

// UNDER THE FACTORY'S RULE at_budget stop, A LEASED JOB THAT REPORTS ITS
// SPEND REACHING ITS BUDGET IS STOPPED, not asked: its lease ends as a stop,
// it carries no cap question, it is back in Backlog as a person's stop, and
// its log says the rule stopped it.
func TestALeasedJobAtItsBudgetStopsUnderTheFactorysRule(t *testing.T) {
	f := setup(t)
	stopAtBudget(t, f)
	it := f.add(t, factory.Item{Assignee: "sam", Cap: 1,
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Spent: .5, Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhasePending}}}})
	held, err := f.desk.Pull(worker("writer", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	report := factory.RunReport{Cost: .5, Stages: []factory.StageReport{{Name: "write", State: factory.PhaseRunning, Round: 1}}}
	err = f.desk.Apply(held.ID, held.Worker, false, true, func(it *factory.Item) error { return run.ApplyReport(it, report, f.now) })
	if !errors.Is(err, lease.ErrStopped) {
		t.Fatalf("a job at its budget under stop kept its lease: %v", err)
	}
	got, _ := f.store.Get(it.ID)
	if got.QKind == "cap" || got.Asking != nil || !factory.StoppedByPerson(got) || factory.JobState(got) != "backlog" {
		t.Fatalf("kind %q asking %v stopped %v state %q", got.QKind, got.Asking, factory.StoppedByPerson(got), factory.JobState(got))
	}
	if n := len(got.Stream.Log); n == 0 || got.Stream.Log[n-1].Text != run.AtBudgetStopLine(got) {
		t.Fatalf("log %+v", got.Stream.Log)
	}
}

// A leased runner's report that parks its job on the cap question stops the
// job instead under the rule: the lease ends as a stop, so the runner lets
// go, and nobody is asked to raise the budget.
func TestALeasedJobParkedOnItsCapQuestionStopsUnderTheFactorysRule(t *testing.T) {
	f := setup(t)
	stopAtBudget(t, f)
	it := f.add(t, factory.Item{Assignee: "sam", Cap: 1,
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}, {Name: "polish", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Spent: .5, Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhasePending}, {Name: "polish", Kind: factory.StageChat, State: factory.PhasePending}}}})
	held, err := f.desk.Pull(worker("runner", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	report := factory.RunReport{Cost: 1, Stages: []factory.StageReport{{Name: "write", State: factory.PhaseWaiting, Round: 1}},
		Question: &factory.Asked{Question: "budget of $1 reached · raise it to $2, or stop?", Stage: "write"}, QuestionKind: "cap"}
	err = f.desk.Apply(held.ID, held.Worker, false, true, func(it *factory.Item) error { return run.ApplyReport(it, report, f.now) })
	if !errors.Is(err, lease.ErrStopped) {
		t.Fatalf("report at budget under stop: %v, want stopped", err)
	}
	stoppedAtBudget(t, f, it.ID)
}

// A queued job already at its budget is stopped at the pull, not handed out
// and not asked.
func TestAQueuedJobAtItsBudgetStopsAtThePullUnderTheFactorysRule(t *testing.T) {
	f := setup(t)
	stopAtBudget(t, f)
	it := f.add(t, factory.Item{Assignee: "sam", Cap: 1, Stream: &factory.Stream{Spent: 1}})
	if _, err := f.desk.Pull(worker("writer", "sam")); err == nil {
		t.Fatal("a job at its budget was handed out")
	}
	got, _ := f.store.Get(it.ID)
	if got.QKind == "cap" || !factory.StoppedByPerson(got) {
		t.Fatalf("kind %q stopped %v", got.QKind, factory.StoppedByPerson(got))
	}
}

// A queued job already past its budget, mid-run, is stopped when a runner
// looks for work, rather than held on a cap question.
func TestAPullStopsAJobPastItsBudgetUnderTheFactorysRule(t *testing.T) {
	f := setup(t)
	stopAtBudget(t, f)
	in := recoveryJob()
	in.Cap = 1
	in.Stream.Spent = 1.5
	it := f.add(t, in)
	if held, err := f.desk.Pull(worker("idle", "sam")); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("a job past its budget was granted: %+v, %v", held, err)
	}
	stoppedAtBudget(t, f, it.ID)
}

// When the operator saves at_budget stop, a job already parked on the cap
// question is settled as the rule would have settled it: stopped, back in
// Backlog, no question, the same log line, and its runner's lease ended as a
// person's Stop. A job under its budget, or waiting on anything else, is left.
func TestSettlingAtBudgetStopStopsJobsAlreadyOnTheCapQuestion(t *testing.T) {
	f := setup(t)
	it := f.add(t, factory.Item{Assignee: "sam", Cap: 1,
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}, {Name: "polish", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Spent: .5, Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhasePending}, {Name: "polish", Kind: factory.StageChat, State: factory.PhasePending}}}})
	held, err := f.desk.Pull(worker("runner", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	report := factory.RunReport{Cost: 1, Stages: []factory.StageReport{{Name: "write", State: factory.PhaseWaiting, Round: 1}},
		Question: &factory.Asked{Question: "budget of $1 reached · raise it to $2, or stop?", Stage: "write"}, QuestionKind: "cap"}
	if err := f.desk.Apply(held.ID, held.Worker, false, true, func(it *factory.Item) error { return run.ApplyReport(it, report, f.now) }); err != nil {
		t.Fatalf("report at budget under ask: %v", err)
	}
	if got, _ := f.store.Get(it.ID); got.QKind != "cap" {
		t.Fatalf("not parked on the cap question: %+v", got)
	}
	other := f.add(t, factory.Item{Assignee: "sam", State: factory.StateNeedsYou, Question: "which file?", Cap: 5})
	houseSaysStop(t, f)
	n, err := lease.NewDoors(f.desk).SettleAtBudgetStop()
	if err != nil || n != 1 {
		t.Fatalf("settled %d, %v; want 1", n, err)
	}
	stoppedAtBudget(t, f, it.ID)
	if _, err := f.desk.Renew(held.ID, held.Worker); !errors.Is(err, lease.ErrStopped) {
		t.Fatalf("runner's lease after settle: %v, want stopped", err)
	}
	if got, _ := f.store.Get(other.ID); got.State != factory.StateNeedsYou || got.Question != "which file?" {
		t.Fatalf("another question was settled: %+v", got)
	}
	if n, err := lease.NewDoors(f.desk).SettleAtBudgetStop(); err != nil || n != 0 {
		t.Fatalf("second settle %d, %v; want 0", n, err)
	}
}
