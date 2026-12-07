package lease_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// A HOLD THAT ENDS IS RUNNER TIME ON ITS JOB, per machine: from when the hold
// began to when its runner was last heard, so an expired hold never counts the
// silence after its last heartbeat. Ending once counts once.
func TestAnEndedHoldIsRecordedAsRunnerTimeOnItsMachine(t *testing.T) {
	f := setup(t)
	it := f.add(t, factory.Item{State: factory.StateNew, Stages: []factory.Stage{{Name: "test", Kind: factory.StageCheck, Ask: "true", On: true}}})
	if err := lease.NewDoors(f.desk).Launch(it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.desk.Pull(lease.Worker{ID: "w1", Machine: "build-02", Handle: "sam", TakesUnassigned: map[string]bool{lease.EveryRepo: true}}); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		f.now = f.now.Add(30 * time.Second)
		if _, err := f.desk.Heartbeat(it.ID, "w1"); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := f.store.Get(it.ID)
	if len(got.RunnerTime) != 0 {
		t.Fatalf("a live hold was counted: %+v", got.RunnerTime)
	}
	f.now = f.now.Add(lease.DefaultTTL + time.Hour)
	if _, err := f.desk.Live(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.desk.Live(); err != nil {
		t.Fatal(err)
	}
	got, _ = f.store.Get(it.ID)
	if len(got.RunnerTime) != 1 || got.RunnerTime[0].Machine != "build-02" || got.RunnerTime[0].Seconds != 300 {
		t.Fatalf("runner time = %+v", got.RunnerTime)
	}
}
