package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A fanned-out step's copies cross the wire as step.copies {done, total}, and
// come back onto the step a worker reports; a step without them sends none.
func TestStepCopiesCrossTheWire(t *testing.T) {
	it := factory.Item{ID: 1, State: factory.StateRunning,
		Stages: []factory.Stage{{Name: "test", On: true, Fanout: "per-file"}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", State: factory.PhaseRunning, Round: 1, Copies: &factory.StepCopies{Done: 3, Total: 4}}}}}
	j := FromItem(it)
	raw, err := json.Marshal(j.Steps[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"copies":{"done":3,"total":4}`) {
		t.Fatalf("step = %s, want copies 3 of 4", raw)
	}
	back := ToItem(j)
	if got := back.Stream.Phases[0].Copies; got == nil || *got != (factory.StepCopies{Done: 3, Total: 4}) {
		t.Fatalf("copies back = %+v", got)
	}
	it.Stream.Phases[0].Copies = nil
	if raw, _ = json.Marshal(FromItem(it).Steps[0]); strings.Contains(string(raw), "copies") {
		t.Fatalf("step = %s, want no copies", raw)
	}
}

// A worker reports a step's copies only to a factory that admitted them on
// the pulled job: an older factory reads reports strictly and would refuse
// the whole report. An admitting factory reads them back onto the step.
func TestStepCopiesReachOnlyAFactoryThatAdmitsThem(t *testing.T) {
	report := factory.RunReport{Stages: []factory.StageReport{{Name: "test", State: factory.PhaseRunning, Round: 1, Copies: &factory.StepCopies{Done: 1, Total: 4}}}}
	if got := FromRunReport(report, ReportAdmits{}); got.Steps[0].Copies != nil {
		t.Fatalf("an older factory was sent copies %+v", got.Steps[0].Copies)
	}
	if !WorkerJob(factory.Item{ID: 1}).ReportAdmits().StepCopies {
		t.Fatal("this factory's pulled job does not admit copies")
	}
	sent := FromRunReport(report, ReportAdmits{StepCopies: true})
	back := ToWorkerReport(sent)
	if got := back.Stages[0].Copies; got == nil || *got != (factory.StepCopies{Done: 1, Total: 4}) {
		t.Fatalf("copies read back = %+v, want 1 of 4", got)
	}
}
