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

// UNDER THE FACTORY'S RULE at_budget stop, A LEASED JOB THAT REPORTS ITS
// SPEND REACHING ITS BUDGET IS STOPPED, not asked: its lease is withdrawn,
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
	if !errors.Is(err, lease.ErrWithdrawn) {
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
