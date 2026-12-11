package run

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

// A check's budget follows the job: its declared commands, the time the checked
// work took, and the wall the run still has. These are the figures a person
// cannot set, so the table is the one place they are held to their reasons.
func TestBudgetForFollowsTheJobAndTheWall(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name     string
		declared int
		took     time.Duration
		wall     time.Time
		want     CheckBudget
	}{
		{"a quick leaf gets the floor", 0, 40 * time.Second, time.Time{},
			CheckBudget{Steps: checkStepsBase, Time: checkTimeFloor}},
		{"an unknown time gets the floor", 0, 0, time.Time{},
			CheckBudget{Steps: checkStepsBase, Time: checkTimeFloor}},
		{"each declared command adds a step", 3, 0, time.Time{},
			CheckBudget{Steps: checkStepsBase + 3, Time: checkTimeFloor}},
		{"declared commands stop adding at the ceiling", 500, 0, time.Time{},
			CheckBudget{Steps: checkStepsMax, Time: checkTimeFloor}},
		{"a long job earns half its time", 0, 8 * time.Minute, time.Time{},
			CheckBudget{Steps: checkStepsBase, Time: 4 * time.Minute}},
		{"and no more than the ceiling", 0, 3 * time.Hour, time.Time{},
			CheckBudget{Steps: checkStepsBase, Time: checkTimeMax}},
		{"the wall keeps its margin", 0, time.Hour, now.Add(2 * time.Minute),
			CheckBudget{Steps: checkStepsBase, Time: 2*time.Minute - checkWallMargin}},
		{"a wall that is nearly here leaves the least", 0, time.Hour, now.Add(10 * time.Second),
			CheckBudget{Steps: checkStepsBase, Time: checkTimeLeast}},
		{"a wall far off changes nothing", 0, 8 * time.Minute, now.Add(3 * time.Hour),
			CheckBudget{Steps: checkStepsBase, Time: 4 * time.Minute}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := budgetFor(tc.declared, tc.took, now, tc.wall); got != tc.want {
				t.Fatalf("budget = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The belt speaks at three quarters of either bound and ends the check at the
// whole of it; a budget with no bound set never does either.
func TestCheckBudgetSpeaksAtThreeQuartersAndEndsAtTheWhole(t *testing.T) {
	steps := CheckBudget{Steps: 12}
	if steps.wrapUp(8, 0) || !steps.wrapUp(9, 0) {
		t.Fatalf("steps wrapUp at 8 = %v, at 9 = %v, want the note on the ninth of twelve", steps.wrapUp(8, 0), steps.wrapUp(9, 0))
	}
	if steps.spent(11, 0) || !steps.spent(12, 0) {
		t.Fatalf("steps spent at 11 = %v, at 12 = %v, want the end on the twelfth", steps.spent(11, 0), steps.spent(12, 0))
	}
	clock := CheckBudget{Time: 4 * time.Minute}
	if clock.wrapUp(0, 3*time.Minute-time.Second) || !clock.wrapUp(0, 3*time.Minute) {
		t.Fatal("the note must come at three of four minutes")
	}
	if clock.spent(0, 4*time.Minute-time.Second) || !clock.spent(0, 4*time.Minute) {
		t.Fatal("the end must come at four minutes")
	}
	var none CheckBudget
	if none.wrapUp(1000, time.Hour) || none.spent(1000, time.Hour) {
		t.Fatal("a budget with nothing set must bound nothing")
	}
}

// The supervisor works the budget out where it launches the check: the leaf's
// own running time, from what it reported, and the nearer of the context's
// deadline and the run's own elapsed limit.
func TestSupervisorBudgetsAReviewCheckFromTheLeafsTimeAndTheWall(t *testing.T) {
	store, err := plandb.Open(filepath.Join(t.TempDir(), "plan.json"), "run-test", "root", "The run", "drive the plan")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	supervisor := NewSupervisor(store, t.TempDir(), 1, Limits{}, nil)
	supervisor.checkOf["chk"] = "leaf"
	supervisor.worked["leaf"] = 10 * time.Minute
	check := plandb.Task{TaskSpec: plandb.TaskSpec{ID: "chk", Role: plandb.RoleCheck, Checks: []string{"true", "true"}}}

	if got := supervisor.checkBudget(context.Background(), check); got != (CheckBudget{Steps: checkStepsBase + 2, Time: 5 * time.Minute}) {
		t.Fatalf("budget with no wall = %+v, want half the leaf's ten minutes and a step per declared command", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	supervisor.limits.Elapsed = 2 * time.Minute
	supervisor.began = time.Now()
	got := supervisor.checkBudget(ctx, check)
	if got.Time > 2*time.Minute-checkWallMargin || got.Time < 2*time.Minute-checkWallMargin-5*time.Second {
		t.Fatalf("budget under an elapsed limit = %+v, want the two minutes less the wall's margin", got)
	}

	short, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	got = supervisor.checkBudget(short, check)
	if got.Time > time.Minute-checkWallMargin || got.Time < time.Minute-checkWallMargin-5*time.Second {
		t.Fatalf("budget under a nearer deadline = %+v, want the minute less the wall's margin", got)
	}
}
