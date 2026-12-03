package run

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const repoCapWords = "The repository acme/api has reached its monthly Factory cap of $50.00, so its jobs are paused. An admin can raise the cap in the organization's policy."

// A REPO, TEAM OR ORGANIZATION CAP PAUSES THE JOB AND ASKS. A step the
// organization's model door stopped at one of those caps does not fail: the
// job waits on a person under the spending limit, with the cap's own sentence,
// and a yes runs the step again once the cap is raised.
func TestAnOrganizationCapPausesTheJobAndAsks(t *testing.T) {
	var rounds atomic.Int32
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
			if rounds.Add(1) == 1 {
				return factory.StageResult{}, factory.SpendCapStop{Limit: "repo", Words: repoCapWords}
			}
			return done(""), nil
		}),
	}, nil)
	id, err := g.st.Add(context.Background(), factory.Item{Title: "capped", Cap: 5, Stages: []factory.Stage{chat("build")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.st.Update(id, func(it *factory.Item) error { it.Stages[0].On = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.asked(id, repoCapWords+" · Carry on once the cap is raised, or stop?")
	if it.QKind != factory.QKindSpendCap || factory.NeedsKind(it) != factory.NeedsSpendingLimit {
		t.Fatalf("kind %q needs %q", it.QKind, factory.NeedsKind(it))
	}
	if err := g.r.Answer(id, true, ""); err != nil {
		t.Fatal(err)
	}
	it = g.waitState(id, factory.StateLanded)
	if rounds.Load() != 2 || it.Cap != 5 {
		t.Fatalf("rounds %d cap %v", rounds.Load(), it.Cap)
	}
}

// No stops the job, as it does at the job's own budget.
func TestNoAtAnOrganizationCapStopsTheJob(t *testing.T) {
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
			return factory.StageResult{}, factory.SpendCapStop{Limit: "team", Words: "The team Platform has reached its monthly Factory cap of $1.00, so its jobs are paused. An admin can raise the cap in the organization's policy."}
		}),
	}, nil)
	id, err := g.st.Add(context.Background(), factory.Item{Title: "capped", Cap: 5, Stages: []factory.Stage{chat("build")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.st.Update(id, func(it *factory.Item) error { it.Stages[0].On = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	g.asked(id, "The team Platform has reached its monthly Factory cap of $1.00, so its jobs are paused. An admin can raise the cap in the organization's policy. · Carry on once the cap is raised, or stop?")
	if err := g.r.Answer(id, false, ""); err != nil {
		t.Fatal(err)
	}
	if it := g.waitState(id, factory.StateNew); it.Question != "" {
		t.Fatalf("a stopped job still asks %q", it.Question)
	}
}
