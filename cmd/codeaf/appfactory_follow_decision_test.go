package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"strings"
	"testing"
)

// The desktop engine talks to a separate factory with no local runner,
// no manager chat and no working directory on this machine.
func TestAppFactoryFollowDecisionAgainstAttachedServer(t *testing.T) {
	f := startActionFactory(t)
	p := signedIn(t, f, 1, "alice")
	for _, action := range []string{"answer", "control"} {
		t.Run(action, func(t *testing.T) {
			head := strings.Repeat("a", 40)
			it := f.create(t, factory.Item{
				State: factory.StateNeedsYou, Assignee: "alice", Cap: 5, Publish: "pr", HeadCommit: head,
				QKind: "scope", Question: "Review incomplete", Asking: &factory.Asked{Stage: factory.FollowPRStep, Question: "Review incomplete", With: factory.AskedYou},
				PullRequest: &factory.PullRequest{Number: 11, State: factory.PROpen, HeadSHA: head, Draft: true, ChecksRead: true, ReviewsRead: true, Checks: factory.PRChecks{Passed: 1}, Mergeable: factory.MergeableYes, CI: "ci ✓", ReadinessKey: "snapshot"},
				FollowUp:    &factory.PRFollowUp{Kind: "readiness", State: "needs_you", HeadSHA: head, Attempt: 1, Limit: 3},
				Stream:      &factory.Stream{Phases: []factory.Phase{{Name: factory.FollowPRStep, State: factory.PhaseWaiting, Round: 1}}},
			})
			j := p.job(t, it.ID)
			if !j.Can.Answer || !j.FollowUp.CanRetryReadiness || j.NeedsYou.Question.ID == "" {
				t.Fatal("no active decision")
			}
			params := map[string]any{"factory": p.conn.ID, "job": it.ID, "expect": map[string]any{"version": j.Version, "state": api.StateNeedsYou}}
			kind := "readiness"
			if action == "answer" {
				params["question_id"] = j.NeedsYou.Question.ID
				params["words"] = "  verify the checks  "
				kind = "pr"
			} else {
				params["mode"] = "resume_pipeline"
			}
			before := f.postCount()
			out := p.act2(t, "factory.job_"+action, params)
			if f.postCount() != before+1 || out.Current == nil || out.Current.State != api.StateQueued || out.Current.FollowUp.Kind != kind || out.Current.Can.Answer || out.Current.NeedsYou != nil {
				t.Fatalf("posted %d on %s, missing queued result", f.postCount()-before, action)
			}
			snap := f.snapshot(t, it.ID)
			_, code, _ := p.w.call("factory.job_"+action, params)
			if code == "" || f.snapshot(t, it.ID) != snap {
				t.Fatalf("replayed %s was accepted", action)
			}
			if action == "control" && code != appwire.CodeStale {
				t.Fatalf("stale retry returned %s", code)
			}
		})
	}
}
