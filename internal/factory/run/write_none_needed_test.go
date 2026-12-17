package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// writeNoneRig is a write round's job on a fresh checkout pinned at its HEAD,
// and the item it would be stored as with result on its write step.
func writeNoneRig(t *testing.T) (Job, func(factory.StageResult) factory.Item) {
	t.Helper()
	dir := gitRig(t)
	st, _ := factory.ShippedStage("write")
	job := Job{Item: wdItem(), Stage: st, Dir: dir}
	job.Item.ChangeBase = mustGit(t, dir, "rev-parse", "HEAD")
	stored := func(res factory.StageResult) factory.Item {
		it := job.Item
		it.Stages = []factory.Stage{st}
		it.Stream = &factory.Stream{Phases: []factory.Phase{{Name: st.Name, Kind: factory.StageChat, Result: &res}}}
		return it
	}
	return job, stored
}

// factory-playground#1, job 36: a Write whose issue was already fixed had two
// answers, another round that finds the same checkout or a stop. A round with
// no change, whether it says done or says none is needed, is now marked so the
// person can go on with no change, and is told it may say so.
func TestAWriteWithNoChangeCanGoOnWithNone(t *testing.T) {
	for name, said := range map[string]factory.StageResult{
		"said done":        {Done: true, Output: "Fixed the double count."},
		"said none needed": {Done: false, Output: "The refund is already counted once on this branch."},
	} {
		t.Run(name, func(t *testing.T) {
			job, stored := writeNoneRig(t)
			res := unchangedWrite(job.Stage, job, said)
			if res.Done {
				t.Fatal("a write with no change reads as done")
			}
			if !strings.HasPrefix(res.Output, factory.WriteUnchanged) || !strings.Contains(res.Output, said.Output) {
				t.Fatalf("output = %q, want the mark and the round's own words", res.Output)
			}
			if !strings.Contains(res.Output, "If none is needed, report done: false and say why") {
				t.Fatalf("the round is not told it may say none is needed: %q", res.Output)
			}
			if !factory.AcceptableStep(stored(res), 0) {
				t.Fatal("the person cannot go on with no change")
			}
			if again := unchangedWrite(job.Stage, job, res); again.Output != res.Output {
				t.Fatalf("a marked round was marked again: %q", again.Output)
			}
		})
	}
}

// A write that changed something keeps its own verdict, and an unfinished
// write that is not marked still cannot be taken as it stands.
func TestAWriteThatChangedSomethingIsLeftAlone(t *testing.T) {
	job, stored := writeNoneRig(t)
	if err := os.WriteFile(filepath.Join(job.Dir, "ledger.go"), []byte("package ledger\n// fixed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, said := range []factory.StageResult{{Done: true, Output: "fixed"}, {Done: false, Output: "half way"}} {
		res := unchangedWrite(job.Stage, job, said)
		if res.Done != said.Done || res.Output != said.Output {
			t.Fatalf("unchangedWrite(%+v) = %+v", said, res)
		}
		if !said.Done && factory.AcceptableStep(stored(res), 0) {
			t.Fatal("an unfinished write with a change can be taken as it stands")
		}
	}
}

func TestWriteNoChangeDecisionNeedsTheRunnerMeasurement(t *testing.T) {
	job, stored := writeNoneRig(t)
	said := factory.StageResult{Done: true, Output: factory.WriteUnchanged + "\n" + sayWriteNoneNeeded + "\nI think it is fixed."}
	measured := unchangedWrite(job.Stage, job, said)
	if measured.Done || !factory.AcceptableStep(stored(measured), 0) {
		t.Errorf("copying the runner's words bypassed the clean checkout check: %+v", measured)
	}
	said.Done = false
	if factory.AcceptableStep(stored(said), 0) {
		t.Error("an unmeasured Write is acceptable on its own words")
	}
	plan := stored(measured)
	plan.Stages[0].Name, plan.Stream.Phases[0].Name = "plan", "plan"
	if factory.AcceptableStep(plan, 0) {
		t.Error("a plan was accepted as an unchanged Write")
	}
	unreadable := job
	unreadable.Item.ChangeBase = "unknown"
	if factory.AcceptableStep(stored(unchangedWrite(job.Stage, unreadable, measured)), 0) {
		t.Error("an unreadable checkout kept an earlier measurement")
	}
	if err := os.WriteFile(filepath.Join(job.Dir, "new.go"), []byte("package ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if factory.AcceptableStep(stored(unchangedWrite(job.Stage, job, measured)), 0) {
		t.Error("a changed checkout kept an earlier measurement")
	}
}

func TestVerifiedUnchangedWriteTravelsOnlyToAnAdmittingFactory(t *testing.T) {
	job, stored := writeNoneRig(t)
	measured := unchangedWrite(job.Stage, job, factory.StageResult{Done: true})
	report := factory.RunReport{Stages: []factory.StageReport{{Name: "write", State: factory.PhaseWaiting, Result: &measured}}}
	for _, admitted := range []bool{false, true} {
		var admits api.ReportAdmits
		if admitted {
			admits = api.WorkerJob(stored(measured)).ReportAdmits()
		}
		back := api.ToWorkerReport(api.FromRunReport(report, admits))
		if got := factory.AcceptableStep(stored(*back.Stages[0].Result), 0); got != admitted {
			t.Errorf("admitted = %t, acceptable after worker report = %t", admitted, got)
		}
	}
}
