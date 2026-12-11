package run

// The review round's check has a budget, and this file is the one place it is
// stated. A check reads a finished leaf against its acceptance: one comparison,
// a few commands. Nothing used to bound it, so a check that kept finding one
// more thing to verify (crops, zooms and pixel counts over a screenshot the
// worker had already read, 23 steps and counting) went on until the run's wall
// cut it, and the run answered "deadline, not settled" over work that had
// succeeded.
//
// THE BUDGET IS THE JOB'S, NOT A FLAG. How much a check may spend follows what
// it checks: its commands (a declared check is at least one step), and the time
// the checked work itself took. The figures are constants here and nowhere else,
// so a person has no knob to set and no figure to drift from the one in force.
//
// THE MECHANISM IS THE WORKER'S OWN, carried the way the step cap is: the
// supervisor works the budget out when it launches a check and hands it through
// the context ([WithCheckBudget]); [BashWorker.Run] reads it between steps. At
// three quarters of the budget the belt tells the check, in its own voice
// ([Agent.Steer], the road the same-action note rides), to answer now.
// At the whole budget the check ends unfinished: its result is a "check:" answer,
// which the review round already reads as a note on the checked leaf and no fix
// task ([Supervisor.recordCheckFinding]), so the run settles on the worker's own
// result with the check's silence said on the leaf, and never runs on to the wall.

import (
	"context"
	"fmt"
	"time"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

const (
	// checkStepsBase is the commands a check gets before it must answer: read the
	// result, run the declared commands, probe a sentence or two the commands do
	// not cover. A check that has not concluded by a dozen is re-verifying.
	checkStepsBase = 12
	// checkStepsMax keeps a leaf that declares many checks from earning a long
	// check: each declared command adds one step to the base, up to this many.
	checkStepsMax = 40
	// checkTimeFloor is the least time a check gets, so a leaf that took a few
	// seconds still has room for a test suite and a model call or two. The figure
	// comes from the run it was written for: its checks took 13 seconds a step.
	checkTimeFloor = 3 * time.Minute
	// checkTimeMax caps the share a long job earns; a check that has not answered
	// in ten minutes is not going to.
	checkTimeMax = 10 * time.Minute
	// checkWallMargin is what the run's wall keeps clear after a check's whole
	// budget: the room to write the check's ending, complete the root and print.
	checkWallMargin = 30 * time.Second
	// checkTimeLeast is the shortest budget a nearly spent wall can leave. The
	// wall still ends the run if it comes first; this only keeps the check from
	// being cut before it can read a single result.
	checkTimeLeast = 15 * time.Second
)

// CheckBudget is how much a review check may spend before it must answer. A
// zero field is no bound of that kind, the way zero is on [Limits].
type CheckBudget struct {
	// Steps is the finished steps the check may take, the answer's own included.
	Steps int
	// Time is how long the check may run from the moment its worker starts.
	Time time.Duration
}

type checkBudgetKey struct{}

// WithCheckBudget returns a context that carries the budget a check worker
// holds itself to. A worker that ignores it is unbounded, not broken, the way a
// worker that ignores [WithStepsPerTask] is uncapped.
func WithCheckBudget(ctx context.Context, budget CheckBudget) context.Context {
	return context.WithValue(ctx, checkBudgetKey{}, budget)
}

// CheckBudgetOf answers the budget carried by a context the supervisor built,
// and the zero budget (no bound at all) when there is none.
func CheckBudgetOf(ctx context.Context) CheckBudget {
	budget, _ := ctx.Value(checkBudgetKey{}).(CheckBudget)
	return budget
}

// budgetFor works out one check's budget at the moment it is launched. took is
// how long the checked work ran (zero when unknown, which gives the floor), now
// is the launch moment and wall the run's own end where it has one.
func budgetFor(declared int, took time.Duration, now, wall time.Time) CheckBudget {
	steps := min(checkStepsBase+declared, checkStepsMax)
	span := min(max(checkTimeFloor, took/2), checkTimeMax)
	if !wall.IsZero() {
		span = min(span, max(wall.Sub(now)-checkWallMargin, checkTimeLeast))
	}
	return CheckBudget{Steps: steps, Time: span}
}

// wrapUp reports whether the budget is three quarters spent: the moment the
// belt says, once, that the check should answer.
func (b CheckBudget) wrapUp(steps int, elapsed time.Duration) bool {
	return b.Steps > 0 && steps >= b.Steps-b.Steps/4 || b.Time > 0 && elapsed >= b.Time-b.Time/4
}

// spent reports whether the whole budget is used.
func (b CheckBudget) spent(steps int, elapsed time.Duration) bool {
	return b.Steps > 0 && steps >= b.Steps || b.Time > 0 && elapsed >= b.Time
}

// checkWrapUpSpoken is the belt's own voice, said once into the turn that is
// still running when three quarters of the budget are gone. Like the other
// sentences the belt speaks it is not the person's and it is not a step: it
// says what was observed and the one thing to do about it. THE ANSWERS ARE THE
// CHECK'S OWN THREE ([checkSection]), so a check told to answer is not told a
// shape it was not taught.
const checkWrapUpSpoken = "your check budget is nearly spent: give your answer now, with the evidence you already have, and do not start new verification. Finish with plandb done <your id> --result 'holds: <why>' when every sentence holds and every declared check ran, 'does not hold: <the unmet requirement, and the command that showed it>' when one does not, or 'check: <what you could not prove>'. A check that goes on without an answer is ended unfinished and proves nothing."

// checkUnfinished is the result of a check that spent its whole budget with no
// verdict. It opens "check:", the answer a check gives when it could not prove
// something, which the review round records as a note on the checked leaf and
// turns into no fix: the leaf's own result stands, and the note says the check
// did not finish.
func checkUnfinished(steps int, elapsed time.Duration) string {
	return fmt.Sprintf("check: the check did not finish: it spent its budget (%d steps, %s) without an answer, so nothing here has been confirmed or disproved and this work stands on its worker's own result.",
		steps, elapsed.Round(time.Second))
}

// reviewCheck says a task is the review round's own check, the one task the
// budget governs. A check a planner added by hand carries the check role but
// not the review mark, and is its worker's to size.
func reviewCheck(task plandb.Task) bool {
	return task.Role == plandb.RoleCheck && task.ReviewCheck
}
