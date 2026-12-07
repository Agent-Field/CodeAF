package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── HOW LONG A RUN TOOK, KEPT SO THE NEXT ONE CAN BE FORECAST ────────────────
//
// A running task's "about 40 minutes left" is only honest when it is read off
// runs that already finished. Before this table the engine kept a run's start
// (task_runs) and dropped it at the end, so there was nothing to read. Now a
// fresh run that ends with its task Done leaves one row: the time from its
// start to its end, filed under the same cohort as the ask timings (owner and
// standing order within the workstream). Resumed, answered and queued runs are
// not kept: their start is not the work's start.

const taskRunTimingSchema = `
CREATE TABLE IF NOT EXISTS task_run_timings (
	ws TEXT NOT NULL,
	task TEXT NOT NULL,
	task_owner TEXT NOT NULL,
	order_id TEXT NOT NULL,
	done_at TEXT NOT NULL,
	elapsed_ns INTEGER NOT NULL,
	PRIMARY KEY (ws, task)
);
CREATE INDEX IF NOT EXISTS task_run_timing_cohort ON task_run_timings(ws, task_owner, order_id, done_at);
`

// ObserveTaskRunEnd keeps owner's run on task when it was a fresh run and the
// task now reads Done. It is called before the run's lease is dropped.
func (st *Store) ObserveTaskRunEnd(ws, task, owner string, ended time.Time) error {
	return st.wsTx(func(tx *sql.Tx) error {
		var started string
		var resumes int
		var queued, answered bool
		err := tx.QueryRow(`SELECT started, resumes, queued, answered FROM task_runs WHERE ws=? AND task=? AND owner=?`, ws, task, owner).
			Scan(&started, &resumes, &queued, &answered)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if resumes != 0 || queued || answered {
			return nil
		}
		var doc string
		err = tx.QueryRow(`SELECT doc FROM tasks WHERE ws=? AND id=?`, ws, task).Scan(&doc)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var t factory.WorkstreamTask
		if json.Unmarshal([]byte(doc), &t) != nil || t.State != factory.TaskDone {
			return nil
		}
		begin, err := time.Parse(time.RFC3339Nano, started)
		if err != nil || !ended.After(begin) {
			return nil
		}
		_, err = tx.Exec(`INSERT OR IGNORE INTO task_run_timings (ws,task,task_owner,order_id,done_at,elapsed_ns) VALUES (?,?,?,?,?,?)`,
			ws, task, taskTimingOwner(t), t.CameFrom.OrderID, ended.UTC().Format(time.RFC3339Nano), int64(ended.Sub(begin)))
		return err
	})
}

// TaskRunTimings reads the latest distinct finished runs for the same owner
// and standing order (or ad hoc work) within this workstream.
func (st *Store) TaskRunTimings(t factory.WorkstreamTask) ([]time.Duration, error) {
	note("TaskRunTimings")
	return st.readTaskTimings(`SELECT elapsed_ns FROM task_run_timings
		WHERE ws=? AND task_owner=? AND order_id=? AND task<>? ORDER BY done_at DESC LIMIT ?`,
		nil, t.WS, taskTimingOwner(t), t.CameFrom.OrderID, t.ID, taskTimingSamples)
}

// Run keeps each cohort's newest rows so tasks asking about the same work
// share a read while each still excludes its own sample.
func (h *TaskTimingHistory) Run(t factory.WorkstreamTask) ([]time.Duration, error) {
	return h.samples(t, &h.runs, "TaskRunTimingCohort", `SELECT elapsed_ns, task FROM task_run_timings
		WHERE ws=? AND task_owner=? AND order_id=? ORDER BY done_at DESC LIMIT ?`, h.store.TaskRunTimings)
}
