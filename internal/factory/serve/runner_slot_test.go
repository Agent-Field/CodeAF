package serve_test

import (
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/client"
)

// A JOB SAYS WHICH SLOT OF ITS COMPUTER RUNS IT ("Runs on build-02 · slot 3").
// The slot is the one the worker said it is when it attached, recorded on the
// hold when the job is taken, and read beside job.runner. A worker that never
// said its slot (an older one) leaves it out rather than guessing.
//
// The slot and the machine are read as their owner, because a job's machine
// is withheld from anyone who is not the person it belongs to (redactMachines).
func TestJobNamesTheRunnerSlotThatHoldsIt(t *testing.T) {
	f := workerSetupAs(t, "sam")
	job := f.add(t, "sam")
	var third api.WorkerAttached
	f.request(t, "POST", "/v1/workers/attach", "", api.WorkerAttach{Name: "build-02", Machine: "build-02", Handle: "sam", Slots: 4, Slot: 3}, 201, &third)
	f.pull(t, third)
	var got api.Job
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", job.ID), "", nil, 200, &got)
	if got.Runner != "build-02" || got.RunnerSlot != 3 {
		t.Fatalf("runner %q slot %d, want build-02 slot 3", got.Runner, got.RunnerSlot)
	}

	// The client sends the same slot through the compatibility header.
	headerJob := f.add(t, "sam")
	withHeader, err := client.Open(f.server.URL, "").Worker("").Attach(t.Context(), api.WorkerAttach{
		Name: "build-05", Machine: "build-05", Handle: "sam", Slots: 4, Slot: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.pull(t, withHeader)
	got = api.Job{}
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", headerJob.ID), "", nil, 200, &got)
	if got.Runner != "build-05" || got.RunnerSlot != 2 {
		t.Fatalf("runner %q slot %d, want build-05 slot 2", got.Runner, got.RunnerSlot)
	}

	older := f.add(t, "sam")
	var unsaid api.WorkerAttached
	f.request(t, "POST", "/v1/workers/attach", "", api.WorkerAttach{Name: "build-03", Machine: "build-03", Handle: "sam"}, 201, &unsaid)
	f.pull(t, unsaid)
	got = api.Job{}
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", older.ID), "", nil, 200, &got)
	if got.Runner != "build-03" || got.RunnerSlot != 0 {
		t.Fatalf("an older worker's job reads runner %q slot %d", got.Runner, got.RunnerSlot)
	}

	// A slot beyond what a runner can have is not a slot.
	f.request(t, "POST", "/v1/workers/attach", "", api.WorkerAttach{Name: "build-04", Machine: "build-04", Handle: "sam", Slot: api.MaxRunnerSlots + 1}, 422, nil)
}
