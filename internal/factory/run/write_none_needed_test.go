package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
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
