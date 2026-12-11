package run_test

// A review check has a budget, and a check that never concludes is stopped at it.
// The run that wrote these tests did its work in 40 seconds, and its check then
// verified a screenshot ever more finely (crops, zooms, pixel counts) until the
// run's wall cut it off: exit 124, "deadline", not settled, 446k tokens, over work
// that had succeeded. The tests run the real worker seat against a scripted
// provider, so what they pin is what the loop does and not what a stand-in says.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/run"
)

// seatReviewCheck seats the one check the review round would, under the root.
func seatReviewCheck(t *testing.T, store *plandb.Store) *plandb.Task {
	t.Helper()
	check, err := store.AddReviewCheck(plandb.TaskSpec{
		ID:          "chk",
		Title:       "check: the leaf",
		Description: "Acceptance: the page says hello\n\nResult: wrote it",
		Role:        plandb.RoleCheck,
	})
	if err != nil {
		t.Fatalf("seat the review check: %v", err)
	}
	return check
}

// wrapUpsSpoken counts the times the belt told the check its budget was nearly
// spent, in the messages one request carried.
func wrapUpsSpoken(messages []ai.Message) int {
	count := 0
	for _, message := range messages {
		if message.Role == "user" && strings.Contains(messageContent(message), "your check budget is nearly spent") {
			count++
		}
	}
	return count
}

// isCheckSeat says the request belongs to a review check's worker, by the
// section only a check's opening carries.
func isCheckSeat(messages []ai.Message) bool {
	for _, message := range messages {
		if message.Role == "user" && strings.Contains(messageContent(message), "## Who checks this work") {
			return true
		}
	}
	return false
}

// A check that keeps finding one more thing to verify is told once, at three
// quarters of its steps, to give its verdict, and is ended at the whole of them.
// It ends as a finished check that answered "check:" and not as a failed task,
// because a failed check would fail the run over work nothing refuted.
func TestBashWorkerEndsAReviewCheckThatNeverConcludesAtItsStepBudget(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PLANDB_BIN", stubCLI(t))
	store := runOpenStore(t)
	storeDir := filepath.Dir(store.Path())
	check := seatReviewCheck(t, store)
	// Every look is a different command, so the same-action law has nothing to
	// say: the budget is the only bound between this check and forever.
	var calls atomic.Int32
	seat := &seat{ever: func(context.Context, []ai.Message) (*ai.Response, error) {
		return toolReply(fmt.Sprintf(`{"command":"echo look %d"}`, calls.Add(1))), nil
	}}
	worker := run.NewBashWorker(store, t.TempDir(), "test/model", seat)

	report, err := worker.Run(run.WithCheckBudget(runContext(t), run.CheckBudget{Steps: 8}), *check)

	if err != nil {
		t.Fatalf("a check that spent its budget failed instead of ending unfinished: %v", err)
	}
	if !strings.HasPrefix(report.Result, "check: ") || !strings.Contains(report.Result, "did not finish") {
		t.Fatalf("result = %q, want a check answer that says it did not finish", report.Result)
	}
	if strings.HasPrefix(report.Result, "holds:") || strings.HasPrefix(report.Result, "does not hold:") {
		t.Fatalf("result = %q, an unfinished check must not pass or fail the work", report.Result)
	}
	if report.Steps != 8 {
		t.Fatalf("report steps = %d, want the eight the budget allowed", report.Steps)
	}
	// The bound is on work: no ninth call reached the provider.
	if got := calls.Load(); got != 8 {
		t.Fatalf("the provider received %d calls, want exactly the budget's eight", got)
	}
	if told := wrapUpsSpoken(seat.last(t)); told != 1 {
		t.Fatalf("the check was told to answer %d times, want exactly once", told)
	}
	lines := rawTrajectory(t, storeDir, check.ID)
	end := endLine(t, lines)
	if end.Steps != 8 || !strings.Contains(end.Reason, "check's budget") || end.Result != report.Result {
		t.Fatalf("the ending reads %d steps with %q and result %q, want the budget's reason and the unfinished answer", end.Steps, end.Reason, end.Result)
	}
	if len(lines) != 10 {
		t.Fatalf("the trajectory holds %d lines, want the opening line, eight steps and the ending", len(lines))
	}
}

// A check that is stuck inside one model call reaches no step boundary to be
// told at or ended on, so its clock ends the turn itself.
func TestBashWorkerEndsAReviewCheckStuckInOneCallAtItsClock(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PLANDB_BIN", stubCLI(t))
	store := runOpenStore(t)
	check := seatReviewCheck(t, store)
	seat := &seat{ever: func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	worker := run.NewBashWorker(store, t.TempDir(), "test/model", seat)
	started := time.Now()

	report, err := worker.Run(run.WithCheckBudget(runContext(t), run.CheckBudget{Time: 300 * time.Millisecond}), *check)

	if err != nil {
		t.Fatalf("a check whose clock rang failed instead of ending unfinished: %v", err)
	}
	if !strings.HasPrefix(report.Result, "check: ") || !strings.Contains(report.Result, "did not finish") {
		t.Fatalf("result = %q, want a check answer that says it did not finish", report.Result)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("the check ran %s on a 300ms clock", took)
	}
}

// A check that answers inside its budget is not touched by it: it is not told to
// hurry, its verdict stands as the store carries it, and its ending is the
// store's own, as it was before checks had a budget.
func TestBashWorkerLeavesAReviewCheckThatConcludesWithinItsBudgetAlone(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PLANDB_BIN", stubCLI(t))
	store := runOpenStore(t)
	storeDir := filepath.Dir(store.Path())
	check := seatReviewCheck(t, store)
	if _, err := store.Claim(check.ID, check.ID); err != nil {
		t.Fatalf("claim the check: %v", err)
	}
	const verdict = "holds: the page says hello"
	var calls atomic.Int32
	seat := &seat{ever: func(context.Context, []ai.Message) (*ai.Response, error) {
		if calls.Add(1) == 2 {
			// The verdict lands in the store the way `plandb done` writes it.
			if _, err := store.Done(check.ID, check.ID, verdict, nil, nil); err != nil {
				t.Errorf("write the verdict: %v", err)
			}
		}
		return toolReply(`{"command":"true"}`), nil
	}}
	worker := run.NewBashWorker(store, t.TempDir(), "test/model", seat)

	report, err := worker.Run(run.WithCheckBudget(runContext(t), run.CheckBudget{Steps: 8, Time: time.Minute}), *check)

	if err != nil {
		t.Fatalf("a check that answered in time failed: %v", err)
	}
	if report.Result != verdict {
		t.Fatalf("result = %q, want the check's own verdict %q", report.Result, verdict)
	}
	if told := wrapUpsSpoken(seat.last(t)); told != 0 {
		t.Fatalf("a check two steps into eight was told to answer %d times, want never", told)
	}
	end := endLine(t, rawTrajectory(t, storeDir, check.ID))
	if end.Reason != "finished in the store" || end.Result != verdict {
		t.Fatalf("the ending reads %q with result %q, want the store's own ending", end.Reason, end.Result)
	}
}

// A check whose last allowed step is its verdict keeps the verdict: the store's
// ending outranks the budget, the way it outranks the step cap.
func TestBashWorkerKeepsTheVerdictOfACheckThatConcludesOnItsLastStep(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PLANDB_BIN", stubCLI(t))
	store := runOpenStore(t)
	check := seatReviewCheck(t, store)
	if _, err := store.Claim(check.ID, check.ID); err != nil {
		t.Fatalf("claim the check: %v", err)
	}
	const verdict = "does not hold: the page says goodbye"
	var calls atomic.Int32
	seat := &seat{ever: func(context.Context, []ai.Message) (*ai.Response, error) {
		n := calls.Add(1)
		if n == 4 {
			if _, err := store.Done(check.ID, check.ID, verdict, nil, nil); err != nil {
				t.Errorf("write the verdict: %v", err)
			}
		}
		return toolReply(fmt.Sprintf(`{"command":"echo look %d"}`, n)), nil
	}}
	worker := run.NewBashWorker(store, t.TempDir(), "test/model", seat)

	report, err := worker.Run(run.WithCheckBudget(runContext(t), run.CheckBudget{Steps: 4}), *check)

	if err != nil || report.Result != verdict {
		t.Fatalf("report = %q, err = %v, want the verdict written on the budget's last step", report.Result, err)
	}
}

// THE RUN SETTLES INSTEAD OF HITTING ITS WALL. The work is done in one step; its
// check never concludes. Without a budget the check runs to the wall and the run
// answers incomplete; with one it ends unfinished, the root's own result stands,
// a note on the checked leaf says the check did not finish, and no fix task is
// started over a verdict nobody gave.
func TestRunSettlesWhenItsReviewCheckNeverConcludes(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	t.Setenv("CODEAF_PLANDB_BIN", stubCLI(t))
	store := runOpenStore(t)
	rootID := store.RootID()
	const answer = "wrote hello into page.txt"
	var checkCalls atomic.Int32
	var rootOnce sync.Once
	seat := &seat{ever: func(_ context.Context, messages []ai.Message) (*ai.Response, error) {
		if isCheckSeat(messages) {
			return toolReply(fmt.Sprintf(`{"command":"echo verifying more finely %d"}`, checkCalls.Add(1))), nil
		}
		rootOnce.Do(func() {
			if _, err := store.Done(rootID, rootID, answer, nil, nil); err != nil {
				t.Errorf("write the root's ending: %v", err)
			}
		})
		return toolReply(`{"command":"true"}`), nil
	}}
	factory := func(plandb.Task) run.Worker {
		return run.NewBashWorker(store, t.TempDir(), "test/model", seat)
	}
	wall, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	started := time.Now()

	outcome, summary := run.Start(wall, run.Spec{
		Store:   store,
		Slots:   2,
		Limits:  run.Limits{ReviewRound: true},
		Factory: factory,
	})

	if wall.Err() != nil {
		t.Fatalf("the run reached its wall after %s: the check was never stopped", time.Since(started))
	}
	if outcome != run.OutcomeDone {
		t.Fatalf("outcome = %q (%s), want %q: an unfinished check must not fail the run", outcome, summary.Failure, run.OutcomeDone)
	}
	if summary.Result != answer {
		t.Fatalf("run result = %q, want the worker's own %q", summary.Result, answer)
	}
	checks := tasksWithRole(store, plandb.RoleCheck)
	if len(checks) != 1 {
		t.Fatalf("check tasks = %d, want the round's one", len(checks))
	}
	check := checks[0]
	if check.Status != plandb.StatusDone || !strings.HasPrefix(check.Result, "check: the check did not finish") {
		t.Fatalf("check = %s with result %q, want done and unfinished", check.Status, check.Result)
	}
	if got := checkCalls.Load(); got < 2 || got > 40 {
		t.Fatalf("the check made %d calls, want it stopped by its budget", got)
	}
	notes := store.Notes(rootID, 10)
	if len(notes) != 1 || notes[0].Agent != "check" || !strings.Contains(notes[0].Body, "did not finish") {
		t.Fatalf("notes on the checked work = %+v, want one from the check saying it did not finish", notes)
	}
	for _, task := range store.Tasks() {
		if strings.HasPrefix(task.Title, "fix: ") {
			t.Fatalf("an unfinished check started the fix task %q", task.Title)
		}
	}
	if root := store.Task(rootID); root.Status != plandb.StatusDone || root.Result != answer {
		t.Fatalf("root = %s with result %q, want the worker's own ending left in place", root.Status, root.Result)
	}
}

// THE BUDGET REACHES ONLY THE REVIEW ROUND'S CHECK. The supervisor hands it to
// the check it seated, and nothing else: not the leaf, not the root, and not a
// task a planner gave the check role by hand, whose worker sizes its own job.
func TestSupervisorHandsTheBudgetToTheReviewCheckAlone(t *testing.T) {
	store := runOpenStore(t)
	if _, err := store.AddMany([]plandb.TaskSpec{{ID: "by-hand", Title: "check: by hand", Role: plandb.RoleCheck}}); err != nil {
		t.Fatalf("seed the hand-made check: %v", err)
	}
	seen := map[string]run.CheckBudget{}
	var mu sync.Mutex
	seat := newFakeSeat()
	seat.actions["root"] = splitRoot(t, store, plandb.TaskSpec{ID: "l1", Title: "the leaf"})
	factory := func(plandb.Task) run.Worker {
		return funcWorker(func(ctx context.Context, task plandb.Task) (run.Report, error) {
			mu.Lock()
			seen[task.ID] = run.CheckBudgetOf(ctx)
			mu.Unlock()
			if task.Role == plandb.RoleCheck && task.ReviewCheck {
				return run.Report{Result: "holds: it does", Steps: 1}, nil
			}
			return seat.workerFor(task).Run(ctx, task)
		})
	}
	supervisor := run.NewSupervisor(store, t.TempDir(), 2, run.Limits{ReviewRound: true}, factory)

	if outcome := supervisor.Run(runContext(t)); outcome != run.OutcomeDone {
		t.Fatalf("outcome = %q, want %q", outcome, run.OutcomeDone)
	}

	var review string
	for _, check := range tasksWithRole(store, plandb.RoleCheck) {
		if check.ReviewCheck {
			review = check.ID
		}
	}
	if review == "" {
		t.Fatal("the review round seated no check")
	}
	if got := seen[review]; got.Steps <= 0 || got.Time <= 0 {
		t.Fatalf("the review check's budget = %+v, want both bounds set", got)
	}
	for _, id := range []string{"l1", "by-hand", store.RootID()} {
		if got, ran := seen[id]; !ran || got != (run.CheckBudget{}) {
			t.Fatalf("task %s ran = %v with budget %+v, want it run with none", id, ran, got)
		}
	}
}
