package factory

import "time"

// FirstExecution is when a worker began actual work. Stream creation and
// StartedBy are scheduling events. Neither proves a step ran. Older records
// can still carry the first round in the phase or its attempt history.
func FirstExecution(it Item) time.Time {
	if !it.FirstExecutedAt.IsZero() {
		return it.FirstExecutedAt
	}
	var first time.Time
	see := func(t time.Time) {
		if !t.IsZero() && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	if it.AgentField != nil {
		see(it.AgentField.Began)
	}
	if it.Stream != nil {
		for _, phase := range it.Stream.Phases {
			see(phase.Started)
			for _, r := range phase.Rounds {
				see(r.Started)
			}
		}
	}
	return first
}
