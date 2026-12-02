package serve

import (
	"fmt"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A STEP'S CONVERSATION, KEPT WHERE THE JOB IS ──────────────────────────
//
// A step's chat is a file on the runner that ran it, so an organization's
// factory had only its manager's thread. A worker the factory admits
// (api.Job.StepConversations) sends each finished round's conversation in its
// report; the factory keeps it by job, step and round in its own store, never
// on the job, so a job's read stays the size it was. Only the lease holder's
// report reaches here (the report door checks the lease first), and only a
// step the job has, in a round it ran, is kept. Reading them back keeps the
// job read's rule on who may see a job.

// checkStepConversations refuses a report whose step conversations a factory
// could not keep as sent: too many for one report, or one naming no step or
// round, or carrying a line of an unknown kind or past the bounds.
func checkStepConversations(cs []factory.StepConversation) error {
	if len(cs) > factory.StepConversationsPerReport {
		return fmt.Errorf("a report carries at most %d step conversations", factory.StepConversationsPerReport)
	}
	for _, c := range cs {
		if !factory.ValidStepConversation(c) {
			return fmt.Errorf("step conversation %q round %d names a step and a round of known lines within bounds", c.Step, c.Round)
		}
	}
	return nil
}

// ranStepRounds is the step conversations whose step the job has and whose
// round that step has reached; a runner that reshaped its steps since may name
// one the job no longer has, which is left out rather than kept under a step
// nobody can read.
func ranStepRounds(it factory.Item, cs []factory.StepConversation) []factory.StepConversation {
	var out []factory.StepConversation
	for _, c := range cs {
		for _, ph := range factory.AllPhases(it) {
			if ph.Name == c.Step && c.Round <= max(ph.Round, lastRound(ph.Rounds)) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func lastRound(rounds []factory.RoundLine) int {
	most := 0
	for _, r := range rounds {
		most = max(most, r.Round)
	}
	return most
}

// keepStepConversations keeps each of cs for job id. A conversation that
// could not be written is said on the job's activity, never dropped silently.
func (h *Handler) keepStepConversations(id int, cs []factory.StepConversation) {
	if h.config.Store == nil {
		return
	}
	for _, c := range cs {
		if err := h.config.Store.PutStepConversation(id, c); err != nil {
			h.noteKept(id, fmt.Sprintf("the %s step's round %d conversation could not be kept: %s", c.Step, c.Round, err))
		}
	}
}
