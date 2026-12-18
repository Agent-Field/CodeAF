package lease_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

func TestBudgetAllowsApprovedMergePull(t *testing.T) {
	f := setup(t)
	head := strings.Repeat("1", 40)
	m := factory.MergeRun{Confirmed: true, Repo: "acme/api", PR: 25, BaseBranch: "main", By: "sam", State: factory.MergeAsked, Commit: head, At: f.now}
	it := f.add(t, factory.Item{State: factory.StateShipped, Assignee: "sam", Cap: 1, Stream: &factory.Stream{Spent: 1}, Publish: "pr", HeadCommit: head, Merging: &m, PullRequest: &factory.PullRequest{Number: 25, BaseBranch: "main", State: factory.PROpen, HeadSHA: head, Mergeable: factory.MergeableYes, ChecksRead: true, ReviewsRead: true}})
	if err := lease.NewDoors(f.desk).Merge(it.ID, m); err != nil {
		t.Fatal(err)
	}
	runner := worker("merger", "sam")
	if _, err := f.desk.Pull(runner); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("legacy runner could collect a merge: %v", err)
	}
	runner.ReviewedMerge = true
	held, err := f.desk.Pull(runner)
	if err != nil {
		t.Fatalf("approved merge at cap refused: %v", err)
	}
	if held.Job != it.ID {
		t.Fatalf("merge job=%d, want %d", held.Job, it.ID)
	}
	if signals, err := f.desk.Drain(held.ID, held.Worker); err != nil || len(signals) != 1 || signals[0].Verb != lease.SignalMerge {
		t.Fatalf("expected one merge signal: %v %v", signals, err)
	}
	if err := f.desk.CheckPublish(held.ID, held.Worker); err != nil {
		t.Fatalf("fresh confirmation was refused: %v", err)
	}
	if err := f.store.Update(it.ID, func(cur *factory.Item) error { cur.PullRequest.BaseBranch = "release"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := f.desk.CheckPublish(held.ID, held.Worker); err == nil {
		t.Fatal("server allowed the runner to merge a retargeted PR")
	}
	if err := f.desk.HandBack(held.ID, held.Worker); err != nil {
		t.Fatal(err)
	}
	if saved, err := f.store.GetSaved(it.ID); err != nil || saved.Merging == nil || saved.Merging.State != factory.MergeFailed || saved.State != factory.StateShipped {
		t.Fatalf("disconnected merge left runnable: %+v %v", saved.Merging, err)
	}
	if _, err := f.desk.Pull(runner); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("replayed a collected merge: %v", err)
	}
}

func TestBudgetKeepsApprovedPublicationLease(t *testing.T) {
	f := setup(t)
	it := f.add(t, factory.Item{Assignee: "sam", Publishing: true, Cap: 1, Stream: &factory.Stream{Spent: .5}})
	held, err := f.desk.Pull(worker("publisher", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	err = f.desk.Apply(held.ID, held.Worker, false, false, func(it *factory.Item) error { it.Stream.Spent = 1; return nil })
	if err != nil {
		t.Fatalf("approved publication progress revoked lease: %v", err)
	}
	if err := f.desk.CheckPublish(held.ID, held.Worker); err != nil {
		t.Fatal(err)
	}
	if err := lease.NewDoors(f.desk).Stop(it.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.desk.CheckPublish(held.ID, held.Worker); err == nil {
		t.Fatal("Stop did not stop publication")
	}
}

func TestBudgetStillRejectsPaidStepDuringApprovedWrite(t *testing.T) {
	for _, merging := range []bool{false, true} {
		t.Run(map[bool]string{false: "publication", true: "merge"}[merging], func(t *testing.T) {
			f := setup(t)
			it := factory.Item{Assignee: "sam", Publishing: !merging, Cap: 1,
				Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}},
				Stream: &factory.Stream{Spent: .5, Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhasePending}}}}
			if merging {
				it.Merging = &factory.MergeRun{Commit: "abc123", State: factory.MergeQueued}
			}
			it = f.add(t, it)
			runner := worker("writer", "sam")
			runner.ReviewedMerge = true
			held, err := f.desk.Pull(runner)
			if err != nil {
				t.Fatal(err)
			}
			report := factory.RunReport{Cost: .5, Stages: []factory.StageReport{{Name: "write", State: factory.PhaseRunning, Round: 1}}}
			err = f.desk.Apply(held.ID, held.Worker, false, false, func(it *factory.Item) error { return run.ApplyReport(it, report, f.now) })
			if !errors.Is(err, lease.ErrWithdrawn) {
				t.Fatalf("paid step at cap beside approved write: %v, want withdrawn", err)
			}
		})
	}
}

func TestBudgetAllowsPublishAnywayAtLifetimeCap(t *testing.T) {
	f := setup(t)
	it := factory.Item{Assignee: "sam", State: factory.StateNeedsYou, QKind: factory.QKindOutOfAttempts, Cap: 1, SpentBefore: .5, HeadCommit: "abc123",
		Change: &factory.Change{Files: []factory.ChangedFile{{Path: "docs.md"}}},
		Stages: []factory.Stage{{Name: "inspect", Kind: factory.StageCheck, When: "touches auth"}, {Name: "post", Kind: factory.StagePost, Ask: "pr"}, {Name: "model", Kind: factory.StageChat}},
		Stream: &factory.Stream{Spent: .5, Cur: 1, Phases: []factory.Phase{
			{Name: "inspect", Kind: factory.StageCheck, State: factory.PhaseSkipped, SkipReason: "no auth files"},
			{Name: "post", Kind: factory.StagePost, State: factory.PhaseWaiting, Result: &factory.StageResult{Claims: []factory.Claim{{Medium: "policy", Evidence: factory.EveryCheckPolicy}}}},
			{Name: "model", Kind: factory.StageChat, State: factory.PhasePending},
		}}}
	if err := factory.DecidePublishAnyway(&it, "sam", f.now); err != nil {
		t.Fatal(err)
	}
	it = f.add(t, it)
	if err := lease.NewDoors(f.desk).Answer(it.ID, true, factory.ChoiceTryOnceMore); err != nil {
		t.Fatal(err)
	}
	held, err := f.desk.Pull(worker("publisher", "sam"))
	if err != nil {
		t.Fatalf("Publish anyway at lifetime cap refused: %v", err)
	}
	if err := f.desk.CheckPublish(held.ID, held.Worker); err != nil {
		t.Fatal(err)
	}
	if err := f.desk.Apply(held.ID, held.Worker, false, false, func(it *factory.Item) error {
		return run.ApplyReport(it, factory.RunReport{Stages: []factory.StageReport{{Name: "post", State: factory.PhaseRunning, Round: 1}}}, f.now)
	}); err != nil {
		t.Fatalf("approved post at lifetime cap refused: %v", err)
	}
	if err := f.desk.Apply(held.ID, held.Worker, false, false, func(it *factory.Item) error {
		return run.ApplyReport(it, factory.RunReport{Stages: []factory.StageReport{{Name: "model", State: factory.PhaseRunning, Round: 1}}}, f.now)
	}); !errors.Is(err, lease.ErrWithdrawn) {
		t.Fatalf("paid step beside Publish anyway: %v, want withdrawn", err)
	}
}

func TestExpiredMergeDoesNotRetryFollowPR(t *testing.T) {
	for _, release := range []string{"expiry", "handback", "requeue"} {
		testMergeRelease(t, release)
	}
}

func testMergeRelease(t *testing.T, release string) {
	t.Helper()
	for _, outcome := range []string{"unreported", factory.MergeFailed, factory.MergeMerged} {
		t.Run(release+"/"+outcome, func(t *testing.T) {
			f := setup(t)
			head := strings.Repeat("1", 40)
			review := factory.MergeRun{Confirmed: true, Repo: "acme/api", PR: 25, BaseBranch: "main", By: "owner", State: factory.MergeAsked, Commit: head, At: f.now}
			it := f.add(t, factory.Item{
				State: factory.StateShipped, Assignee: review.By, Cap: 2, Autonomy: factory.AutonomyAuto,
				Stream:   &factory.Stream{Spent: 1, Phases: []factory.Phase{{Name: factory.FollowPRStep, Kind: factory.StageChat, State: factory.PhaseDone, Round: 1}}},
				FollowUp: &factory.PRFollowUp{Kind: "pr", State: "healthy", HeadSHA: head},
				Publish:  "pr", HeadCommit: head, Merging: &review,
				PullRequest: &factory.PullRequest{Number: review.PR, BaseBranch: review.BaseBranch, State: factory.PROpen, HeadSHA: head, Mergeable: factory.MergeableYes, ChecksRead: true, ReviewsRead: true},
			})
			if err := lease.NewDoors(f.desk).Merge(it.ID, review); err != nil {
				t.Fatal(err)
			}
			runner := worker("merger", review.By)
			runner.ReviewedMerge = true
			held, err := f.desk.Pull(runner)
			if err != nil {
				t.Fatal(err)
			}
			if signals, err := f.desk.Drain(held.ID, held.Worker); err != nil || len(signals) != 1 || signals[0].Verb != lease.SignalMerge {
				t.Fatalf("merge: %v %v", signals, err)
			}
			if outcome != "unreported" {
				report := &factory.MergeReport{State: outcome, Why: "repository refused"}
				if outcome == factory.MergeMerged {
					pr := *it.PullRequest
					pr.State = factory.PRMerged
					report.PR = &pr
				}
				if err := f.desk.Apply(held.ID, held.Worker, false, false, func(cur *factory.Item) error {
					return run.ApplyReport(cur, factory.RunReport{Merge: report}, f.now)
				}); err != nil {
					t.Fatal(err)
				}
			}
			switch release {
			case "handback":
				err = f.desk.HandBack(held.ID, held.Worker)
			case "requeue":
				err = f.desk.Requeue(it.ID, held.Worker)
			default:
				f.now = held.ExpiresAt
				if expired, expireErr := f.desk.Expire(); expireErr != nil || len(expired) != 1 {
					t.Fatalf("expiry: %v %v", expired, expireErr)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.store.GetSaved(it.ID)
			if err != nil {
				t.Fatal(err)
			}
			if factory.PlanStepRecovery(&got, f.now) || got.Recovery != nil || got.Failure != nil || got.Question != "" {
				t.Fatalf("merge loss caused a step retry: failure=%+v recovery=%+v", got.Failure, got.Recovery)
			}
			if got.FollowUp == nil || got.FollowUp.State != "healthy" || got.Stream.Phases[0].State != factory.PhaseDone || got.Stream.Phases[0].Failure != nil {
				t.Fatalf("completed Follow PR changed: %+v", got.FollowUp)
			}
			if got.State != factory.StateShipped {
				t.Fatalf("job state after merge release: %q", got.State)
			}
			if outcome == factory.MergeMerged {
				if got.Merging != nil || got.PullRequest.State != factory.PRMerged {
					t.Fatal("successful merge report was lost")
				}
			} else if got.Merging == nil || got.Merging.State != factory.MergeFailed || outcome == factory.MergeFailed && got.Merging.Why != "repository refused" {
				t.Fatalf("lost merge failure: %+v", got.Merging)
			}
			if _, err := f.desk.Pull(runner); !errors.Is(err, lease.ErrNoJob) {
				t.Fatalf("expired merge replayed: %v", err)
			}
		})
	}
}
