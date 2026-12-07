package main

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

// endedStageChecks is the checks this conversation run started at or after
// since and saw end, with how each ended: the counts over all of them and the
// latest [factory.MaxStepChecks]. A check started before the run belongs to
// an earlier one, and a running check has not ended. Nil when none ended.
func endedStageChecks(current []verification.CurrentCheck, since time.Time) *factory.StepChecks {
	var out *factory.StepChecks
	for _, check := range current {
		if check.Outcome == "running" || check.CompletedAt == nil || check.StartedAt.Before(since) {
			continue
		}
		if out == nil {
			out = &factory.StepChecks{}
		}
		switch check.Outcome {
		case factory.CheckEndedPassed:
			out.Passed++
		case factory.CheckEndedFailed:
			out.Failed++
		}
		out.Checks = append(out.Checks, factory.CheckEnd{ID: check.ID, Purpose: check.Purpose, Outcome: check.Outcome, EndedAt: *check.CompletedAt})
	}
	if out != nil && len(out.Checks) > factory.MaxStepChecks {
		out.Checks = out.Checks[len(out.Checks)-factory.MaxStepChecks:]
	}
	return out
}
