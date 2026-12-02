package lease_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// RUNNER TIME CARRIES AN AMOUNT ONLY WHERE THE OPERATOR PRICED ITS MACHINE,
// at the price in force when the hold ended: a later price change rewrites
// nothing already counted, and an unpriced machine's time carries no amount.
func TestAnEndedHoldOnAPricedMachineRecordsItsAmountAtThePriceThen(t *testing.T) {
	f := setup(t)
	if _, err := f.store.ChangeRunnerSettings(func(s *store.RunnerSettings) error {
		s.RunnerPrices = map[string]float64{"build-02": 12}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	hold := func(machine string) factory.Item {
		it := f.add(t, factory.Item{State: factory.StateNew, Stages: []factory.Stage{{Name: "test", Kind: factory.StageCheck, Ask: "true", On: true}}})
		if err := lease.NewDoors(f.desk).Launch(it.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.desk.Pull(lease.Worker{ID: "w-" + machine, Machine: machine, Handle: "sam", TakesUnassigned: map[string]bool{lease.EveryRepo: true}}); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			f.now = f.now.Add(30 * time.Second)
			if _, err := f.desk.Heartbeat(it.ID, "w-"+machine); err != nil {
				t.Fatal(err)
			}
		}
		f.now = f.now.Add(lease.DefaultTTL + time.Hour)
		if _, err := f.desk.Live(); err != nil {
			t.Fatal(err)
		}
		got, _ := f.store.Get(it.ID)
		return got
	}
	priced := hold("build-02")
	if len(priced.RunnerTime) != 1 || priced.RunnerTime[0].Seconds != 300 || priced.RunnerTime[0].PricedSeconds != 300 || priced.RunnerTime[0].USD != 1 {
		t.Fatalf("priced runner time = %+v", priced.RunnerTime)
	}
	unpriced := hold("build-03")
	if len(unpriced.RunnerTime) != 1 || unpriced.RunnerTime[0].Seconds != 300 || unpriced.RunnerTime[0].PricedSeconds != 0 || unpriced.RunnerTime[0].USD != 0 {
		t.Fatalf("unpriced runner time = %+v", unpriced.RunnerTime)
	}
	if _, err := f.store.ChangeRunnerSettings(func(s *store.RunnerSettings) error {
		s.RunnerPrices = map[string]float64{"build-02": 48}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, _ := f.store.Get(priced.ID)
	if again.RunnerTime[0].USD != 1 {
		t.Fatalf("a later price rewrote counted time: %+v", again.RunnerTime)
	}
}
