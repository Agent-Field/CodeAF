package worker

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorythread "github.com/Agent-Field/codeaf/internal/factory/thread"
)

// ── A STEP'S FINISHED ROUNDS, SENT TO THE FACTORY ─────────────────────────
//
// A step's chat is a file on this machine, so a factory elsewhere could show
// only the manager's thread. A factory that admits them
// (api.ReportAdmits.StepConversations) is sent each finished round's
// conversation once the round has a line on its step (a round has a line only
// after it ends), at most [factory.StepConversationsPerReport] a report; the
// rest ride the next. A round is marked sent only when the report carrying it
// is acknowledged, so an unanswered report sends it again and the factory
// keeps the round once.

func conversationKey(step string, round int) string {
	return step + "\x00" + strconv.Itoa(round)
}

// owedConversations reads the finished rounds of cur's steps that this lease
// has not yet had acknowledged, oldest step first, at most
// [factory.StepConversationsPerReport]. A round whose chat is not on this
// machine (it ran elsewhere before the job moved here) has nothing to send and
// is marked as such. more says rounds are still owed beyond the ones returned.
func (j *job) owedConversations(cur factory.Item) (out []factory.StepConversation, keys []string, more bool) {
	if !j.admits.StepConversations || j.threadOnly {
		return nil, nil, false
	}
	if j.conversed == nil {
		j.conversed = map[string]bool{}
	}
	for _, ph := range factory.AllPhases(cur) {
		for _, r := range ph.Rounds {
			chat := strings.TrimSpace(r.Chat)
			key := conversationKey(ph.Name, r.Round)
			if chat == "" || r.Round < 1 || j.conversed[key] {
				continue
			}
			if len(out) == factory.StepConversationsPerReport {
				return out, keys, true
			}
			c := factorythread.ReadStep(chat, ph.Name, r.Round)
			if len(c.Entries) == 0 {
				j.conversed[key] = true
				continue
			}
			out, keys = append(out, c), append(keys, key)
		}
	}
	return out, keys, false
}

// ── A PERSON'S MESSAGE TO A RUNNING STEP ─────────────────────────────────
//
// The factory hands a step message on every beat until a report settles it
// (lease.SignalStepMessage). The runner gives it to the step's running
// conversation or says the step is not running; either is kept as a receipt
// ([factory.StepMessageReceipt]) and sent in the next report to a factory
// that admits them, then forgotten once that report is acknowledged. A
// message this lease already has a receipt for is never handed twice.

// stepNotRunningWhy is a receipt's reason for a message whose step was not
// running when the runner was handed it.
const stepNotRunningWhy = "the step was not running when its runner was handed the message"

// stepMessage carries one step message signal through the runner. It answers
// an error only when the message should be handed again on a later beat.
func (j *job) stepMessage(id, step, words string, round int) error {
	j.mu.Lock()
	_, held := j.stepReceipts[id]
	settled := j.stepSettled[id]
	j.mu.Unlock()
	if held || settled || id == "" || !j.admits.StepMessages || j.threadOnly {
		// A thread-only lease runs no step; the factory closes the message
		// when the step's round ends.
		return nil
	}
	receipt := factory.StepMessageReceipt{ID: id, State: factory.StepMessageDelivered}
	switch err := j.o.Runner.StepMessage(j.id, step, words, round); {
	case err == nil:
	case errors.Is(err, factory.ErrStepNotRunning):
		receipt.State, receipt.Why = factory.StepMessageUndelivered, stepNotRunningWhy
	default:
		return err
	}
	j.mu.Lock()
	if j.stepReceipts == nil {
		j.stepReceipts = map[string]factory.StepMessageReceipt{}
	}
	j.stepReceipts[id] = receipt
	j.mu.Unlock()
	return nil
}

// owedStepReceipts is every receipt not yet acknowledged, in a stable order.
func (j *job) owedStepReceipts() []factory.StepMessageReceipt {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]factory.StepMessageReceipt, 0, len(j.stepReceipts))
	for _, r := range j.stepReceipts {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b factory.StepMessageReceipt) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// settleStepReceipts forgets the receipts an acknowledged report carried.
func (j *job) settleStepReceipts(ids []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, id := range ids {
		delete(j.stepReceipts, id)
		if j.stepSettled == nil {
			j.stepSettled = map[string]bool{}
		}
		j.stepSettled[id] = true
	}
}
