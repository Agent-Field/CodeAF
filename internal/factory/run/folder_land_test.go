package run

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A FOLDER JOB FINISHES WHERE IT LANDS (owner decision 2, 2026-11-17): done
// on its local branch with its proof, no approval waiting and nothing
// published, whether its own loop or a worker's report lands it, and even
// when a check fell short, since nothing leaves the machine.
func TestAFolderJobFinishesOnItsLocalBranch(t *testing.T) {
	for _, state := range []factory.State{factory.StateLanded, factory.StateShipped} {
		t.Run(string(state), func(t *testing.T) {
			now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
			it := factory.Item{ID: 7, Repo: "/home/me/proj", Kind: factory.KindIssue, Title: "Tidy", State: factory.StateRunning, HeadCommit: strings.Repeat("b", 40),
				Proof:  []factory.Claim{{Text: "tests pass", OK: false}},
				Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", State: factory.PhaseDone}}, Log: []factory.LogLine{{Text: "branch: factory/7-tidy"}}}}
			if err := FinishReport(&it, state, now); err != nil {
				t.Fatal(err)
			}
			if it.State != factory.StateShipped || factory.JobState(it) != "done" || it.Approval != nil || it.PullRequest != nil {
				t.Fatalf("folder job = state %q (%s) approval %+v pr %+v", it.State, factory.JobState(it), it.Approval, it.PullRequest)
			}
			last := it.Stream.Log[len(it.Stream.Log)-1].Text
			if want := factory.FolderFinishedWords("factory/7-tidy", "/home/me/proj"); !strings.Contains(last, want) {
				t.Fatalf("last line = %q, want %q", last, want)
			}
		})
	}
}

// A job on a repository still waits at its proof gate as it always did.
func TestARepositoryJobStillLandsForItsApproval(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	it := factory.Item{ID: 8, Repo: "acme/api", Kind: factory.KindIssue, Title: "Tidy", State: factory.StateRunning,
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", State: factory.PhaseDone}}}}
	if err := FinishReport(&it, factory.StateLanded, now); err != nil {
		t.Fatal(err)
	}
	if it.State != factory.StateLanded {
		t.Fatalf("repository job = %q, want landed", it.State)
	}
}

// MANUAL HOLDS EVERY JOB AT ITS PROOF APPROVAL, A FOLDER JOB TOO: it lands
// and waits for the person, and a report that it shipped without that
// approval is refused. Nothing is published; the approval lands it on its
// local branch (the lease's SignOff).
func TestAManualFolderJobWaitsForItsProofApproval(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	fresh := func() factory.Item {
		return factory.Item{ID: 9, Repo: "/home/me/proj", Kind: factory.KindIssue, Title: "Tidy", State: factory.StateRunning, Autonomy: factory.AutonomyManual,
			Proof:  []factory.Claim{{Text: "tests pass", OK: true}},
			Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", State: factory.PhaseDone}}, Log: []factory.LogLine{{Text: "branch: factory/9-tidy"}}}}
	}
	it := fresh()
	if err := FinishReport(&it, factory.StateLanded, now); err != nil {
		t.Fatal(err)
	}
	if it.State != factory.StateLanded || it.PullRequest != nil {
		t.Fatalf("manual folder job = %q pr %+v, want landed and waiting for its approval", it.State, it.PullRequest)
	}
	it = fresh()
	if err := FinishReport(&it, factory.StateShipped, now); err == nil || !strings.Contains(err.Error(), "requires proof approval") {
		t.Fatalf("a manual folder job shipped without its approval: %v (state %q)", err, it.State)
	}
}

// AN APPROVED FOLDER JOB STAYS FINISHED when the worker that still held it
// reports after the approval: its late "landed" does not put it back at the
// gate, and its "shipped" is not refused, which would strand its lease.
func TestALateWorkerReportLeavesAnApprovedFolderJobFinished(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	for _, state := range []factory.State{factory.StateLanded, factory.StateShipped} {
		it := factory.Item{ID: 9, Repo: "/home/me/proj", Kind: factory.KindIssue, Title: "Tidy", State: factory.StateRunning, Autonomy: factory.AutonomyManual,
			Proof:  []factory.Claim{{Text: "tests pass", OK: true}},
			Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", State: factory.PhaseDone}}, Log: []factory.LogLine{{Text: "branch: factory/9-tidy"}}}}
		if err := FinishReport(&it, factory.StateLanded, now); err != nil {
			t.Fatal(err)
		}
		if err := LandInFolder(&it, false, now); err != nil {
			t.Fatal(err)
		}
		if err := FinishReport(&it, state, now.Add(time.Minute)); err != nil {
			t.Fatalf("a late %s report on an approved folder job: %v", state, err)
		}
		if it.State != factory.StateShipped {
			t.Fatalf("a late %s report took the approved folder job to %q", state, it.State)
		}
	}
}
