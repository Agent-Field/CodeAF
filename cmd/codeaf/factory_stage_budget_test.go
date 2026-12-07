package main

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"os"
	"testing"
)

func TestStageBudgetBooksLiveAndReadsChangedCap(t *testing.T) {
	st, _ := chatSpendFloor(t)
	it, err := st.Create(factory.Item{Repo: "acme/api", Cap: 5, Stream: &factory.Stream{Spent: 4}})
	if err != nil {
		t.Fatal(err)
	}
	b := &stageBudget{floor: st, item: it}
	b.Spend(0.5)
	got, _ := st.Get(it.ID)
	if factory.JobSpent(got) != 4.5 || b.total() != 0.5 || b.Refusal() != "" {
		t.Fatalf("budget %+v total %v refusal %s", got, b.total(), b.Refusal())
	}
	_ = st.Update(it.ID, func(cur *factory.Item) error { cur.Cap = 4.5; return nil })
	if b.Refusal() == "" {
		t.Fatal("lowered cap was not enforced")
	}
	_ = st.Update(it.ID, func(cur *factory.Item) error { cur.Cap = 10; return nil })
	if b.Refusal() == "" {
		t.Fatal("an interrupted round lost its stop when the cap rose")
	}
	b = &stageBudget{floor: st, item: it}
	b.Spend(0.5)
	got, _ = st.Get(it.ID)
	if factory.JobSpent(got) != 5 || b.total() != 0.5 {
		t.Fatal("live spending was not recorded exactly once")
	}
}
func TestStageBudgetStopsOnUnavailableAccounting(t *testing.T) {
	b := &stageBudget{}
	if b.Refusal() == "" {
		t.Fatal("no store admitted spending")
	}
	b.Spend(1)
	if b.Refusal() == "" || b.total() != 1 {
		t.Fatal("failed receipt did not stop work")
	}
}

func TestStageBudgetReadOutageCanRecoverWithoutReplacingMeter(t *testing.T) {
	st, _ := chatSpendFloor(t)
	it, err := st.Create(factory.Item{Repo: "acme/api", Cap: 5, Stream: &factory.Stream{Spent: 1}})
	if err != nil {
		t.Fatal(err)
	}
	budget := &stageBudget{floor: st, item: it}
	path := st.ItemPath(it.ID)
	saved := path + ".unread"
	if err := os.Rename(path, saved); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Rename(saved, path) }()
	if budget.Refusal() == "" {
		t.Fatal("unknown budget admitted paid work")
	}
	if err := os.Rename(saved, path); err != nil {
		t.Fatal(err)
	}
	if why := budget.Refusal(); why != "" {
		t.Fatalf("temporary read error permanently stopped the meter: %s", why)
	}
}

// Every live agent of a round asks Refusal ten times a second. An unchanged
// job document answers as it did, and a change to it is read on the next ask.
func TestStageBudgetRefusalReadsTheDocumentOnlyWhenItChanged(t *testing.T) {
	st, _ := chatSpendFloor(t)
	it, err := st.Create(factory.Item{Repo: "acme/api", Cap: 5, Labels: []string{"a", "b", "c", "d", "e", "f"}, Stream: &factory.Stream{Spent: 1}})
	if err != nil {
		t.Fatal(err)
	}
	b := &stageBudget{floor: st, item: it}
	if b.Refusal() != "" {
		t.Fatal("an unspent job refused")
	}
	if n := testing.AllocsPerRun(20, func() { _ = b.Refusal() }); n > 8 {
		t.Fatalf("an unchanged document cost %v allocations an ask; it was decoded again", n)
	}
	_ = st.Update(it.ID, func(cur *factory.Item) error { cur.Cap = 1; return nil })
	if b.Refusal() == "" {
		t.Fatal("a lowered cap was not read on the next ask")
	}
}

// A PRICED CALL BOOKS ITS ANSWERING MODEL ON THE STEP'S ROUND beside the
// round's receipt, so the step's cost can be told by model.
func TestStageBudgetBooksTheAnsweringModelOnTheRound(t *testing.T) {
	st, _ := chatSpendFloor(t)
	it, err := st.Create(factory.Item{Repo: "acme/api", Cap: 5, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "build", RoundCosts: map[int]float64{}}}}})
	if err != nil {
		t.Fatal(err)
	}
	b := &stageBudget{floor: st, item: it, stage: "build", round: 2}
	b.SpendModel(.25, "deepseek/deepseek-v4.1-flash", 1, 100, 10)
	b.SpendModel(.5, "deepseek/deepseek-v4.1-flash", 1, 100, 10)
	b.Spend(.1)
	got, _ := st.Get(it.ID)
	ph := got.Stream.Phases[0]
	if ph.RoundCosts[2] < .8499 || ph.RoundCosts[2] > .8501 {
		t.Fatalf("round receipt %v", ph.RoundCosts)
	}
	if m := ph.RoundModelCosts[2]; len(m) != 1 || m["deepseek/deepseek-v4.1-flash"] != .75 {
		t.Fatalf("round model costs %v", ph.RoundModelCosts)
	}
}
