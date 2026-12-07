package afibrain

import "testing"

func TestTransitionOpenStatesMoveFreely(t *testing.T) {
	open := []TopicState{StateActive, StateWaitingYou, StateWaitingOthers, StateScheduled}
	for _, from := range open {
		for _, to := range open {
			if _, err := Transition(from, Move{To: to}); err != nil {
				t.Errorf("%s → %s: %v", from, to, err)
			}
		}
		for _, to := range []TopicState{StateResolved, StateExpired, StateDismissed} {
			if _, err := Transition(from, Move{To: to}); err != nil {
				t.Errorf("%s → %s: %v", from, to, err)
			}
		}
	}
}

func TestTransitionTerminalStates(t *testing.T) {
	if _, err := Transition(StateResolved, Move{To: StateActive}); err == nil {
		t.Fatal("resolved reopened without a contradicting signal")
	}
	if got, err := Transition(StateResolved, Move{To: StateActive, Reopen: true}); err != nil || got != StateActive {
		t.Fatalf("resolved should reopen on a contradicting signal, got %s %v", got, err)
	}
	for _, from := range []TopicState{StateExpired, StateDismissed} {
		for _, to := range []TopicState{StateActive, StateWaitingYou, StateResolved} {
			if _, err := Transition(from, Move{To: to, Reopen: true}); err == nil {
				t.Errorf("%s must be final, moved to %s", from, to)
			}
		}
	}
	if _, err := Transition(StateActive, Move{To: "bogus"}); err == nil {
		t.Fatal("unknown state accepted")
	}
}

func TestTopicStateOpen(t *testing.T) {
	if !StateWaitingYou.Open() || StateExpired.Open() || StateResolved.Open() {
		t.Fatal("Open() wrong")
	}
}
