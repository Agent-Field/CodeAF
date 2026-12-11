package run

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// EndLostAgentFieldRun ends the recorded execution and its owning step together.
// The caller holds the lease desk and job locks, so old reports cannot revive it.
func EndLostAgentFieldRun(it *factory.Item, step, execution, words string, now time.Time) bool {
	run := factory.AgentFieldRunOf(*it, step)
	if run == nil || run.ExecutionID != execution || !run.Ended.IsZero() || factory.StoppedByPerson(*it) {
		return false
	}
	run.Status, run.Error, run.Ended, run.EndOwed, run.Waiting = "failed", words, now, false, nil
	if it.Stream == nil {
		it.Stream = &factory.Stream{Started: run.Began}
	}
	if step != "" {
		found := false
		for i := range it.Stream.Phases {
			if it.Stream.Phases[i].Name == step {
				it.Stream.Cur = i
				found = true
				break
			}
		}
		if !found {
			it.Stream.Cur = len(it.Stream.Phases)
			it.Stream.Phases = append(it.Stream.Phases, factory.Phase{Name: step, Kind: factory.StageAgentField, State: factory.PhaseRunning, Round: 1})
		}
	}
	attempts := 1
	if i := it.Stream.Cur; i >= 0 && i < len(it.Stream.Phases) {
		attempts = max(attempts, it.Stream.Phases[i].Round)
	}
	failure := factory.NewFailure(step, factory.CodeToolError, words, it.WorktreeMachine, factory.FailureStopped, attempts, now)
	endRun(it, now, &failure)
	for i := range it.Stream.Phases {
		ph := &it.Stream.Phases[i]
		if ph.Name == step || step == "" && ph.State == factory.PhaseRunning {
			ph.State, ph.At, ph.Failure = factory.PhaseFailed, now, &failure
		}
	}
	for i := range run.Phases {
		ph := &run.Phases[i]
		if ph.State == factory.PhaseRunning || ph.State == factory.PhaseWaiting {
			ph.State, ph.At = factory.PhaseFailed, now
		}
	}
	return true
}
