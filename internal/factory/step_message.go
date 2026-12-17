package factory

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// StepMessage is a person's message to one step of a job while it runs: the
// job page's composer on a step. A step's chat lives on the runner that runs
// it, so the factory keeps the message on the job until that runner hears it:
// the runner is handed it on its next beat (lease.SignalStepMessage), gives it
// to the step's running conversation, and says so in its report
// ([StepMessageReceipt]). The step's conversation then carries it as a line
// the person put to the step.
//
// IT IS FOR THE STEP RUNNING NOW. A message is taken only while its step runs
// and keeps that round; one still waiting when the round ended is closed as
// undelivered with the reason, never kept for a later round that would read
// it out of place.
type StepMessage struct {
	ID    string    `json:"id"`
	Step  string    `json:"step"`
	Round int       `json:"round"`
	From  string    `json:"from"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	// State is [StepMessagePending], [StepMessageDelivered] or
	// [StepMessageUndelivered]; Why says why one was undelivered.
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// The states a [StepMessage] is in.
const (
	StepMessagePending     = "pending"
	StepMessageDelivered   = "delivered"
	StepMessageUndelivered = "undelivered"
)

// StepMessagesMost is how many step messages a job keeps; the oldest settled
// ones leave first, and a waiting one never does.
const StepMessagesMost = 100

// StepMessagesPendingMost is how many step messages may wait on a job at once.
const StepMessagesPendingMost = 8

// StepMessageWhyMost bounds a receipt's reason.
const StepMessageWhyMost = 300

// ErrStepNotRunning refuses a message to a step that is not running now.
var ErrStepNotRunning = errors.New("that step is not running now")

// stepRoundEnded is the reason a message still waiting when its round ended
// was not delivered.
const stepRoundEnded = "the step's round ended before the message reached it"

// RunningPhase is the phase of it running now, or false when none is.
func RunningPhase(it Item) (Phase, bool) {
	s := it.Stream
	if s == nil || s.Cur < 0 || s.Cur >= len(s.Phases) || s.Phases[s.Cur].State != PhaseRunning {
		return Phase{}, false
	}
	return s.Phases[s.Cur], true
}

// QueueStepMessage puts m on it for the step running now, as pending in that
// step's round. It refuses a step that is not running ([ErrStepNotRunning]),
// a specified round that has ended, empty words, words past [MessageTextMost], and a job with
// [StepMessagesPendingMost] already waiting.
func QueueStepMessage(it *Item, m StepMessage) error {
	m.Text = strings.TrimSpace(m.Text)
	if m.Text == "" {
		return errors.New("nothing to say")
	}
	if len(m.Text) > MessageTextMost {
		return fmt.Errorf("a step message exceeds %d bytes", MessageTextMost)
	}
	if m.ID == "" || len(m.ID) > 128 {
		return errors.New("a step message needs an id")
	}
	ph, ok := RunningPhase(*it)
	if !ok || ph.Name != m.Step || (m.Round != 0 && m.Round != max(ph.Round, 1)) {
		return fmt.Errorf("%w: %s", ErrStepNotRunning, m.Step)
	}
	waiting := 0
	for _, held := range it.StepMessages {
		if held.State == StepMessagePending {
			waiting++
		}
	}
	if waiting >= StepMessagesPendingMost {
		return fmt.Errorf("%d messages already wait for this job's steps", waiting)
	}
	m.Round, m.State, m.Why = max(ph.Round, 1), StepMessagePending, ""
	it.StepMessages = append(it.StepMessages, m)
	trimStepMessages(it)
	return nil
}

// StepMessageReceipt is what a runner says of a step message it was handed:
// delivered to the step's conversation, or undelivered with why.
type StepMessageReceipt struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// SettleStepMessages applies a runner's receipts to it, then closes as
// undelivered every message still waiting whose round is no longer running.
// A receipt that a message was delivered wins over that close, since the
// round may end before its report arrives; nothing else reopens a message.
func SettleStepMessages(it *Item, receipts []StepMessageReceipt) error {
	for _, r := range receipts {
		if r.ID == "" || len(r.ID) > 128 || len(r.Why) > StepMessageWhyMost || (r.State != StepMessageDelivered && r.State != StepMessageUndelivered) {
			return errors.New("a step message receipt names a message and delivered or undelivered")
		}
	}
	for _, r := range receipts {
		for i := range it.StepMessages {
			m := &it.StepMessages[i]
			if m.ID != r.ID {
				continue
			}
			if m.State == StepMessagePending || (m.State == StepMessageUndelivered && r.State == StepMessageDelivered) {
				m.State, m.Why = r.State, ""
				if r.State == StepMessageUndelivered {
					m.Why = strings.TrimSpace(r.Why)
				}
			}
		}
	}
	ph, running := RunningPhase(*it)
	for i := range it.StepMessages {
		m := &it.StepMessages[i]
		if m.State == StepMessagePending && (!running || ph.Name != m.Step || max(ph.Round, 1) != m.Round) {
			m.State, m.Why = StepMessageUndelivered, stepRoundEnded
		}
	}
	return nil
}

// trimStepMessages keeps it within [StepMessagesMost], dropping the oldest
// settled messages first.
func trimStepMessages(it *Item) {
	for len(it.StepMessages) > StepMessagesMost {
		i := 0
		for i < len(it.StepMessages) && it.StepMessages[i].State == StepMessagePending {
			i++
		}
		if i == len(it.StepMessages) {
			return
		}
		it.StepMessages = append(it.StepMessages[:i], it.StepMessages[i+1:]...)
	}
}
