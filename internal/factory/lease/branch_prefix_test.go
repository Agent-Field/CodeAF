package lease_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// A JOB'S FIRST START STAMPS ITS REPOSITORY'S BRANCH PREFIX on it, which is
// how a runner on another machine learns how to name the branch; a job whose
// branch is already made keeps it, and a repository with no prefix stamps
// nothing.
func TestLaunchStampsTheRepositorysBranchPrefixOnANewJob(t *testing.T) {
	f := setup(t)
	if err := f.store.SetRepoBranchPrefix("Acme/Web", "fx/", "sam", time.Now()); err != nil {
		t.Fatal(err)
	}
	steps := []factory.Stage{{Name: "test", Kind: factory.StageCheck, Ask: "true", On: true}}
	fresh := f.add(t, factory.Item{Repo: "acme/web", Num: 4, State: factory.StateNew, Tier: factory.TierOwner, Stages: steps})
	made := f.add(t, factory.Item{Repo: "acme/web", Num: 5, State: factory.StateNew, Tier: factory.TierOwner, Stages: steps, Change: &factory.Change{Branch: "sam/5-old"}})
	other := f.add(t, factory.Item{Repo: "acme/api", Num: 6, State: factory.StateNew, Tier: factory.TierOwner, Stages: steps})
	doors := lease.NewDoors(f.desk)
	for _, it := range []factory.Item{fresh, made, other} {
		if err := doors.Launch(it.ID); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[int]string{fresh.ID: "fx/", made.ID: "", other.ID: ""} {
		if got, _ := f.store.Get(id); got.BranchPrefix != want {
			t.Fatalf("job %d carries prefix %q, want %q", id, got.BranchPrefix, want)
		}
	}
}
