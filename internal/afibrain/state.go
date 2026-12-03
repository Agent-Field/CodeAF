package afibrain

import "fmt"

// TopicState is where a Topic stands.
type TopicState string

const (
	StateActive        TopicState = "active"
	StateWaitingYou    TopicState = "waiting_you"
	StateWaitingOthers TopicState = "waiting_others"
	StateScheduled     TopicState = "scheduled"
	StateResolved      TopicState = "resolved"
	StateExpired       TopicState = "expired"
	StateDismissed     TopicState = "dismissed"
)

// Known reports whether s is one of the seven states.
func (s TopicState) Known() bool {
	switch s {
	case StateActive, StateWaitingYou, StateWaitingOthers, StateScheduled,
		StateResolved, StateExpired, StateDismissed:
		return true
	}
	return false
}

// Open reports whether the Topic is still being tracked.
func (s TopicState) Open() bool {
	switch s {
	case StateActive, StateWaitingYou, StateWaitingOthers, StateScheduled:
		return true
	}
	return false
}

// Move is one requested state change. Reopen is set only when a new signal
// contradicts a resolution (the flight was cancelled again).
type Move struct {
	To     TopicState
	Reopen bool
}

// Transition is the whole Topic state machine:
//   - the four open states move freely among themselves and to any terminal;
//   - resolved reopens to an open state only on a contradicting signal;
//   - expired and dismissed are final: a later signal with the same key opens
//     a NEW Topic linked to the old one, it never revives this one.
func Transition(from TopicState, m Move) (TopicState, error) {
	if !from.Known() || !m.To.Known() {
		return from, fmt.Errorf("afibrain: unknown topic state %q → %q", from, m.To)
	}
	switch {
	case from.Open():
		return m.To, nil
	case from == StateResolved && m.Reopen && m.To.Open():
		return m.To, nil
	case from == m.To:
		return from, nil
	}
	return from, fmt.Errorf("afibrain: a %s topic cannot become %s", from, m.To)
}
