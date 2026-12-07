package run

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// AtBudgetStopLine is the log line a job gets when the factory's rule
// at_budget stop ([factory.AtBudgetStop]) stopped it at its budget, on this
// computer's loop or on a leased runner's server alike.
func AtBudgetStopLine(it factory.Item) string {
	return "budget of " + dollars(it.Cap) + " reached · job total " + dollars(factory.JobLifetimeSpent(it)) + " · stopped by the factory's rule"
}

// StopAtBudget stops a job the server holds at its budget under the factory's
// rule at_budget stop, where it would have asked: the run is cut, the job is
// back in Backlog as a person's stop, with no question, and its log says the
// rule stopped it. It spends nothing more, so it only tightens.
func StopAtBudget(it *factory.Item, now time.Time) error {
	line := AtBudgetStopLine(*it)
	if err := StopItem(it, now); err != nil {
		return err
	}
	factory.MarkPersonStopped(it)
	it.Asking = nil
	it.Question, it.QKind = "", ""
	it.OverLimit = false
	loopSay(it, now, "fail", line)
	return nil
}
