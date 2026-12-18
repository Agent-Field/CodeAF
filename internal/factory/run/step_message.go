package run

import (
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A PERSON'S MESSAGE, HANDED TO THE STEP RUNNING NOW ────────────────────
//
// A step message ([factory.StepMessage]) is for one step. A steer goes to
// whatever round runs and is kept in the notes for the next; a step message
// is handed only to the conversation of the step it names, and only while
// that step's round is reading: the round's chat stage takes it
// ([Job.StepMessages]) and says whether its conversation took it. Nothing
// buffers it, so it can never reach a later step's conversation.

// StepMessageRequest is one step message on its way to a running chat stage:
// Done receives nil once the step's conversation took it, or why not.
type StepMessageRequest struct {
	Round int
	Step  string
	Words string
	Done  chan<- error
}

// stepMessageHandoff is how long the runner waits for the running chat
// stage to take a message, and stepMessageTaken how long for its
// conversation to say it took it.
const (
	stepMessageHandoff = 500 * time.Millisecond
	stepMessageTaken   = 10 * time.Second
)

// ErrStepNotListening says the step runs but nothing took the message in
// time (a step that is not a conversation, or one between turns); the caller
// tries again later rather than calling it undelivered.
var ErrStepNotListening = errors.New("the running step did not take the message yet")

// stepMessagesOf is c's step message channel, made on first use.
func (lp *floorLoop) stepMessagesOf(c *loopCtl) chan StepMessageRequest {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	if c.stepMessages == nil {
		c.stepMessages = make(chan StepMessageRequest)
	}
	return c.stepMessages
}

// StepMessage hands words to job id's step while its round runs on this
// machine. It answers [factory.ErrStepNotRunning] when that step is not the
// one running, and [ErrStepNotListening] when the step runs but did not take
// the words in time.
func (r *Runner) StepMessage(id int, step, words string, round int) error {
	words = strings.TrimSpace(words)
	if words == "" {
		return nil
	}
	lp := r.loop()
	c := lp.ctl(id)
	if c == nil || c.reverify || !lp.roundRunning(c) {
		return factory.ErrStepNotRunning
	}
	it, err := r.opts.Store.Get(id)
	if err != nil {
		return err
	}
	if ph, ok := factory.RunningPhase(it); !ok || ph.Name != step || (round != 0 && round != max(1, ph.Round)) {
		return factory.ErrStepNotRunning
	}
	done := make(chan error, 1)
	handoff := time.NewTimer(stepMessageHandoff)
	defer handoff.Stop()
	select {
	case lp.stepMessagesOf(c) <- StepMessageRequest{Step: step, Round: round, Words: words, Done: done}:
	case <-handoff.C:
		return ErrStepNotListening
	case <-c.ctx.Done():
		return factory.ErrStepNotRunning
	}
	taken := time.NewTimer(stepMessageTaken)
	defer taken.Stop()
	select {
	case err := <-done:
		return err
	case <-taken.C:
		return ErrStepNotListening
	}
}
