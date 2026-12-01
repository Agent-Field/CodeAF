package lease_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// APPROVING A FOLDER JOB LANDS IT ON ITS LOCAL BRANCH AND PUBLISHES NOTHING:
// Manual held it at the proof gate with the record's consent required as for
// any job, and the approval finishes it where it is, with no publish signal
// to any worker.
func TestApprovingAFolderJobLandsItsLocalBranchWithoutPublishing(t *testing.T) {
	f := setup(t)
	it, held := f.running(t)
	if err := f.store.Update(it.ID, func(x *factory.Item) error {
		x.Repo, x.Product = "/home/me/proj", ""
		x.Autonomy = factory.AutonomyManual
		x.State = factory.StateLanded
		x.Proof = []factory.Claim{{Text: "true passes", OK: true}}
		if x.Stream == nil {
			x.Stream = &factory.Stream{}
		}
		x.Stream.Log = append(x.Stream.Log, factory.LogLine{Text: "branch: factory/1-tidy"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	doors := lease.NewDoors(f.desk)
	if _, err := doors.SignOff(it.ID, false); err == nil || !strings.Contains(err.Error(), "requires a recorded approval") {
		t.Fatalf("an unrecorded approve = %v", err)
	}
	f.state(t, it.ID, factory.StateLanded)
	history, err := record.Open(f.store, record.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := history.Append(context.Background(), record.Event{Kind: record.Approved, Job: it.ID, Handle: "sam"}); err != nil {
		t.Fatal(err)
	}
	if _, err := doors.SignOff(it.ID, false); err != nil {
		t.Fatal(err)
	}
	// The worker that still holds the job finishes after the approval: its
	// done must not take the job back to waiting for an approval it has.
	if err := f.desk.Apply(held.ID, "w1", true, false, func(*factory.Item) error { return nil }); err != nil {
		t.Fatal(err)
	}
	done, err := f.store.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != factory.StateShipped || done.Publishing || done.PublishStatus != nil || done.PullRequest != nil || (done.FollowUp != nil && done.FollowUp.PublishConsent != "") {
		t.Fatalf("approved folder job = state %q publishing %v status %+v pr %+v follow-up %+v", done.State, done.Publishing, done.PublishStatus, done.PullRequest, done.FollowUp)
	}
	last := done.Stream.Log[len(done.Stream.Log)-1].Text
	if want := factory.FolderFinishedWords("factory/1-tidy", "/home/me/proj"); !strings.Contains(last, want) {
		t.Fatalf("last line = %q, want %q", last, want)
	}
	if next, err := f.desk.Pull(lease.Worker{ID: "w2", Handle: "sam", TakesUnassigned: map[string]bool{lease.EveryRepo: true}}); err == nil && next.Job == it.ID {
		t.Fatalf("an approved folder job went back to a worker: %+v", next)
	}
}

// AN APPROVAL MADE ON THIS COMPUTER WITHOUT GITHUB NEVER PUBLISHES, and it is
// known by the record's own mark for it, never by a name: a forge login that
// happens to be spelled like the local runner's name publishes like any other.
func TestALocalApprovalNeverPublishesARepositoryJob(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event record.Event
		local bool
	}{
		{"this computer's approval", record.Event{Kind: record.Approved, Actor: record.Actor{Kind: record.ActorComputer}}, true},
		{"a forge login spelled this-computer", record.Event{Kind: record.Approved, Handle: factory.LocalRunnerHandle}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			it, _ := f.running(t)
			if err := f.store.Update(it.ID, func(x *factory.Item) error {
				x.Autonomy = factory.AutonomyManual
				x.State = factory.StateLanded
				x.Proof = []factory.Claim{{Text: "true passes", OK: true}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			history, err := record.Open(f.store, record.Options{})
			if err != nil {
				t.Fatal(err)
			}
			tc.event.Job = it.ID
			if _, err := history.Append(context.Background(), tc.event); err != nil {
				t.Fatal(err)
			}
			_, err = lease.NewDoors(f.desk).SignOff(it.ID, false)
			if tc.local != errors.Is(err, run.ErrLocalApproval) || !tc.local && err != nil {
				t.Fatalf("sign-off = %v; local approval %v", err, tc.local)
			}
		})
	}
}
