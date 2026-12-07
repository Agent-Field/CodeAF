package factory

import "time"

// The outcomes an ended check may have.
const (
	CheckEndedPassed = "passed"
	CheckEndedFailed = "failed"
	// CheckEndedInstrumentationError is a check whose receipt could not say how it
	// ended.
	CheckEndedInstrumentationError = "instrumentation_error"
)

// MaxStepChecks is the most ended checks a step keeps, the latest ones; the
// counts cover every check the round ended.
const MaxStepChecks = 16

// CheckEnd is one verification check a step ran in its latest round and saw
// end, with how it ended.
type CheckEnd struct {
	ID      string    `json:"id"`
	Purpose string    `json:"purpose"`
	Outcome string    `json:"outcome" enum:"passed,failed,instrumentation_error"`
	EndedAt time.Time `json:"ended_at"`
}

// StepChecks is the verification checks a step's conversation ran and saw end
// in its latest round: how many passed and failed, and the latest
// [MaxStepChecks] of them. It is recorded as the runner sees checks end
// ([SetStepChecks]); a step that ended none, and every step recorded before
// it was kept, has none.
type StepChecks struct {
	Passed int        `json:"passed"`
	Failed int        `json:"failed"`
	Checks []CheckEnd `json:"checks,omitempty"`
}

func (c StepChecks) same(o StepChecks) bool {
	if c.Passed != o.Passed || c.Failed != o.Failed || len(c.Checks) != len(o.Checks) {
		return false
	}
	for i := range c.Checks {
		if c.Checks[i] != o.Checks[i] {
			return false
		}
	}
	return true
}

// SetStepChecks records c on the phase at index while that phase runs round,
// and says whether it wrote. A phase that moved on or is in another round
// keeps what it had. A reading with no ended check writes nothing.
func SetStepChecks(it *Item, index, round int, c StepChecks) bool {
	if it == nil || it.Stream == nil || index < 0 || index >= len(it.Stream.Phases) || len(c.Checks) == 0 && c.Passed == 0 && c.Failed == 0 {
		return false
	}
	ph := &it.Stream.Phases[index]
	if ph.State != PhaseRunning || ph.Round != round {
		return false
	}
	if ph.Checks != nil && ph.Checks.same(c) {
		return false
	}
	c.Checks = append([]CheckEnd(nil), c.Checks...)
	ph.Checks = &c
	return true
}
