package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A RUN IS CLOSED ONCE, AND READS HOW LONG IT TOOK. The first close wins (a
// late sweep cannot rewrite a run that ended by itself), a cut-off run is
// closed at its last sign of life, and reads are newest first per task and
// per plan.
func TestARunRecordClosesOnceAndReadsItsDuration(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.wsDB(true); err != nil {
		t.Fatal(err)
	}
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	open := func(run, task, started string) {
		t.Helper()
		if err := st.OpenTaskRunRecord(factory.TaskRunRecord{ID: run, WS: "ws_1", Task: task, Group: "grp_launch", Doer: afi, StartedBy: "santosh", StartedAt: started}); err != nil {
			t.Fatal(err)
		}
	}
	open("turn_1", "tk_a", "2026-12-07T10:00:00.000000000Z")
	open("turn_2", "tk_a", "2026-12-07T11:00:00.000000000Z")
	open("turn_3", "tk_b", "2026-12-07T11:30:00.000000000Z")
	if err := st.CloseTaskRunRecord("ws_1", "turn_1", "2026-12-07T10:14:00.000000000Z", factory.TaskDone, 12, 0.62, "2026-12-07T10:13:50.000000000Z"); err != nil {
		t.Fatal(err)
	}
	// A second close of the same run, and the sweep, leave it as it ended.
	_ = st.CloseTaskRunRecord("ws_1", "turn_1", "2026-12-07T12:00:00.000000000Z", factory.TaskFailed, 1, 9, "")
	if err := st.CloseOpenTaskRunRecords("ws_1", "tk_a", factory.TaskInterrupted, 0.10, "2026-12-07T11:05:00.000000000Z", "2026-12-07T11:30:00.000000000Z"); err != nil {
		t.Fatal(err)
	}
	runs, err := st.TaskRunRecords("ws_1", "tk_a")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != "turn_2" || runs[1].ID != "turn_1" {
		t.Fatalf("tk_a's runs, newest first: %+v", runs)
	}
	if r := runs[1]; r.Outcome != factory.TaskDone || r.DurationS != 14*60 || r.Steps != 12 || r.USD != 0.62 || r.LastActivityAt != "2026-12-07T10:13:50.000000000Z" || r.Doer.Kind != factory.TaskByAfi {
		t.Fatalf("the finished run reads %+v", r)
	}
	if r := runs[0]; r.Outcome != factory.TaskInterrupted || r.EndedAt != "2026-12-07T11:05:00.000000000Z" || r.DurationS != 5*60 || r.USD != 0.10 {
		t.Fatalf("the cut-off run reads %+v", r)
	}
	plan, err := st.PlanRunRecords("ws_1", "grp_launch")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 3 || plan[0].ID != "turn_3" || plan[0].EndedAt != "" || plan[0].DurationS != 0 {
		t.Fatalf("the plan's runs: %+v", plan)
	}
}
