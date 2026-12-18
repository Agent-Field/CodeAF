package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

func TestFollowPRRetryRequiresBothFreshPytestSelections(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	bin := filepath.Join(root, ".venv", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "python"), []byte("#!/bin/sh\necho PASS\nexit \"${CHECK_EXIT:-0}\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	state, err := verification.SnapshotAt(root)
	if err != nil {
		t.Fatal(err)
	}
	step := factory.FollowPRStep
	old := &factory.StageResult{Output: "The review was positive. The local checks were reported as passing."}
	cmd := ".venv/bin/python -m pytest -q tests/test_basic.py -k "
	for _, s := range []string{"choice_argument_metavar", "metavar"} {
		old.Notes = append(old.Notes, verification.FailurePrefix+" cd "+root+" && "+cmd+"\""+s+"\" · completed; no later measured covering pass")
	}
	it := factory.Item{State: factory.StateShipped, Cap: 10, Publish: "pr", HeadCommit: state.Head,
		PullRequest: &factory.PullRequest{Number: 42, State: factory.PROpen, Draft: true, HeadSHA: state.Head, ChecksRead: true, ReviewsRead: true, Mergeable: factory.MergeableYes, CI: "ci ✓", Checks: factory.PRChecks{Passed: 1}, ReadinessKey: "snapshot"},
		FollowUp:    &factory.PRFollowUp{Kind: "readiness", State: "watching", Limit: 3, HeadSHA: state.Head},
		Stream:      &factory.Stream{Phases: []factory.Phase{{Name: step, Kind: factory.StageChat, State: factory.PhaseWaiting, Result: old}}}}
	// The explicit resume path releases the scope wait before queueing.
	if !factory.QueueCIFollowUp(&it, time.Now()) || it.State != factory.StateQueued || len(it.FollowUp.Unmeasured) != 2 {
		t.Fatalf("lost old requirements: %+v", it.FollowUp)
	}
	job := api.FromItem(it)
	api.PlainStepNotes(&job)
	if len(job.FollowUp.Unmeasured) != 0 || len(it.FollowUp.Unmeasured) != 2 {
		t.Fatal("exposed worker verification details or mutated stored job")
	}
	parent := &repairReportDoor{}
	door := &receiptStageDoor{StageDoor: parent, file: file, dir: root, requireFresh: true, unmeasured: it.FollowUp.Unmeasured}
	t.Cleanup(door.closeVerification)
	conv := &stageConversation{file: file, dir: root, verification: door}
	report := factory.StageResult{Done: true, Repair: &factory.CIRepairResult{Decision: "no_change", Reason: "The checks passed."}}
	wantMissing := func(n int) {
		t.Helper()
		notes, _, _ := conv.VerificationEvidence()
		if factory.MissingCheckResults(notes) != n {
			t.Fatalf("want %d missing, got %v", n, notes)
		}
	}
	wantMissing(2)
	if err := door.Report(t.Context(), report); err == nil {
		t.Fatal("GitHub or worker prose substituted for local checks")
	}
	run(cmd + "different")
	wantMissing(2)
	// The first retry measures a red check while the second is still
	// missing. A further retry must not silently forget that red one.
	run("CHECK_EXIT=7 " + cmd + "choice_argument_metavar")
	notes, _, _ := conv.VerificationEvidence()
	ph := &it.Stream.Phases[0]
	ph.Result = &factory.StageResult{Notes: notes}
	it.State, ph.State = factory.StateShipped, factory.PhaseWaiting
	it.FollowUp.State, it.FollowUp.Readiness = "watching", nil
	if !factory.QueueCIFollowUp(&it, time.Now()) || len(it.FollowUp.Unmeasured) != 2 {
		t.Fatalf("forgot a required check on repeated retry: %+v", it.FollowUp.Unmeasured)
	}
	door.unmeasured = it.FollowUp.Unmeasured
	// Even a prior accepted failure on another step cannot clear this check.
	for _, note := range notes {
		if reason, ok := strings.CutPrefix(note, verification.FailurePrefix+" "); ok {
			door.accepted = append(door.accepted, reason)
		}
	}
	// Start this fixture's journal afresh, as the next worker would.
	if err := os.Rename(verification.ReceiptRoot(file), file+".prior"); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, 0); err != nil {
		t.Fatal(err)
	}
	wantMissing(2)
	run(cmd + "metavar")
	wantMissing(1)
	run("CHECK_EXIT=7 " + cmd + "choice_argument_metavar")
	if err := door.Report(t.Context(), report); err == nil {
		t.Fatal("red selection accepted")
	}
	run(cmd + "choice_argument_metavar")
	wantMissing(0)
	if err := door.Report(t.Context(), report); err != nil {
		t.Fatal(err)
	}
	if parent.reports != 1 || !it.PullRequest.Draft || !strings.HasPrefix(old.Output, "The review") {
		t.Fatal("retry changed publication or original evidence")
	}
	if err := os.WriteFile(filepath.Join(root, "code.txt"), []byte("after"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := door.Report(t.Context(), report); err == nil {
		t.Fatal("stale receipt accepted")
	}
	gitT(t, root, "add", "code.txt")
	gitT(t, root, "-c", "user.name=ZeroPoint95", "-c", "user.email=test@example.invalid", "commit", "-qm", "new head")
	if err := door.Report(t.Context(), report); err == nil {
		t.Fatal("receipt from another revision accepted")
	}
}

func TestPytestUnrunJournalNeedsExactSelection(t *testing.T) {
	root, file, run := repairCheckFixture(t)
	bin := filepath.Join(root, ".venv", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "python"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := ".venv/bin/python -m pytest -k "
	guardUnrunJournal(t, file, "cd "+root+" && "+cmd+"\"metavar\"", "completed")
	run(cmd + "choice_argument_metavar")
	door := &receiptStageDoor{StageDoor: &repairReportDoor{}, file: file, dir: root, requireFresh: true}
	t.Cleanup(door.closeVerification)
	if err := door.Report(t.Context(), factory.StageResult{Done: true}); err == nil {
		t.Fatal("different test cleared the old obligation")
	}
	run(cmd + "metavar")
	if err := door.Report(t.Context(), factory.StageResult{Done: true}); err != nil {
		t.Fatal(err)
	}
	checks, err := verification.Read(file)
	if err != nil || len(checks) != 2 {
		t.Fatal(err, checks)
	}
	guardUnrunJournal(t, file, checks[1].Command, "completed")
	if err := door.Report(t.Context(), factory.StageResult{Done: true}); err == nil {
		t.Fatal("an earlier passing call covered a later missing exit")
	}
}
