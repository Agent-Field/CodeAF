package factory

import (
	"testing"
	"time"
)

func TestCheckPermissionPausePreservesOtherDecisions(t *testing.T) {
	for _, mode := range []string{"manual", "running", "question", "asking", "paused", "permission pause"} {
		t.Run(mode, func(t *testing.T) {
			it := followItem()
			it.PullRequest.Problems = []PRReadProblem{{Area: "checks", Code: PRChecksUnreadable, Summary: "This GitHub token can't read check results for acme/api."}}
			switch mode {
			case "manual":
				it.Manual = true
			case "running":
				it.State = StateRunning
				it.FollowUp.State = "running"
			case "question":
				it.State = StateNeedsYou
				it.Question = "Keep this separate decision"
				it.FollowUp.State = "needs_you"
			case "asking":
				it.State = StateNeedsYou
				it.Asking = &Asked{Stage: "proof"}
			case "paused":
				PauseDecision(&it, 1)
			}
			state, question := it.State, it.Question
			QueueCIFollowUp(&it, time.Now())
			if mode == "permission pause" {
				if it.State != StateNeedsYou || it.FollowUp.BlockedBy != FollowBlockedCheckAccess {
					t.Fatalf("not parked: %+v", it.FollowUp)
				}
			} else if it.State != state || it.Question != question {
				t.Fatalf("replaced %s decision: state=%s question=%s", mode, it.State, it.Question)
			}
			if len(it.Stream.Log) != 1 {
				t.Fatalf("expected one warning: %+v", it.Stream.Log)
			}
			before := len(it.Stream.Log)
			QueueCIFollowUp(&it, time.Now())
			if len(it.Stream.Log) != before {
				t.Fatal("repeated access warning")
			}
		})
	}
}
