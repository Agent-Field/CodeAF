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

// A job run whole by an AgentField reasoner (run_on) pauses at such a cap the
// same way, and a yes starts its run again.
func TestARunOnJobPausesAtAnOrganizationCap(t *testing.T) {
	var runs atomic.Int32
	g := newRig(t, nil, func(o *Options) {
		o.Remote = func(ctx context.Context, job int) error {
			if runs.Add(1) == 1 {
				return factory.SpendCapStop{Limit: "org", Words: "The organization has reached its monthly Factory cap of $9.00, so Factory jobs are paused. An admin can raise the cap in the organization's policy."}
			}
			return nil
		}
	})
	id, err := g.st.Add(context.Background(), factory.Item{Title: "run on", Cap: 5, RunOn: "swe-planner.build"})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.asked(id, "The organization has reached its monthly Factory cap of $9.00, so Factory jobs are paused. An admin can raise the cap in the organization's policy."+factory.SpendCapAsk)
	if it.QKind != factory.QKindSpendCap {
		t.Fatalf("kind %q", it.QKind)
	}
	if err := g.r.Answer(id, true, ""); err != nil {
		t.Fatal(err)
	}
	g.waitState(id, factory.StateShipped)
	if runs.Load() != 2 {
		t.Fatalf("runs %d", runs.Load())
	}
}

// A YES RUNS THE STEP AGAIN ONLY WHEN THE CAP NOW ALLOWS ITS QUOTE. While a cap
// is still in the way the job stays paused and asks again with that cap's own
// sentence; the step does not run until a yes finds room for it.
func TestYesAtAnOrganizationCapWaitsWhileACapIsStillInTheWay(t *testing.T) {
	var rounds, checks atomic.Int32
	const teamWords = "The team Platform has reached its monthly Factory cap of $1.00, so its jobs are paused. An admin can raise the cap in the organization's policy."
	var quotes []float64
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
			if rounds.Add(1) == 1 {
				return factory.StageResult{}, factory.SpendCapStop{Limit: "repo", Words: repoCapWords, QuoteUSD: 0.25}
			}
			return done(""), nil
		}),
	}, func(o *Options) {
		o.SpendCapClear = func(ctx context.Context, job int, stop factory.SpendCapStop) (factory.SpendCapStop, error) {
			quotes = append(quotes, stop.QuoteUSD)
			if checks.Add(1) == 1 {
				return factory.SpendCapStop{Limit: "team", Words: teamWords, QuoteUSD: stop.QuoteUSD}, nil
			}
			return factory.SpendCapStop{}, nil
		}
	})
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
	first := g.asked(id, repoCapWords+factory.SpendCapAsk)
	if err := g.r.Answer(id, true, ""); err != nil {
		t.Fatal(err)
	}
	it := g.asked(id, teamWords+factory.SpendCapAsk)
	if !it.NeedsAt.After(first.NeedsAt) {
		t.Fatalf("the re-ask kept the answered wait (%v), so it keeps its question id", it.NeedsAt)
	}
	if it.QKind != factory.QKindSpendCap || rounds.Load() != 1 {
		t.Fatalf("kind %q rounds %d: a yes ran the step while the team's cap was in the way", it.QKind, rounds.Load())
	}
	if err := g.r.Answer(id, true, ""); err != nil {
		t.Fatal(err)
	}
	g.waitState(id, factory.StateLanded)
	if rounds.Load() != 2 || len(quotes) != 2 || quotes[0] != 0.25 || quotes[1] != 0.25 {
		t.Fatalf("rounds %d quotes %v", rounds.Load(), quotes)
	}
}
