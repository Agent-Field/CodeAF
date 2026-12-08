package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── EVERY RUN OF A TASK, KEPT (E3) ─────────────────────────────────────────
//
// The lease (task_runs) is dropped when a run ends, and task_run_timings keeps
// only fresh runs that finished their task, for the forecast. Neither says
// how the last run went. This table keeps one row per run: opened when the
// run starts, closed once when it ends with the task's state then, its steps
// and what the existing metering says it spent. A row a restart cut off is
// closed by the sweep that settles its task. Reads are per task and per plan,
// newest first.

const taskRunRecordsSchema = `
CREATE TABLE IF NOT EXISTS task_run_records (
	ws       TEXT NOT NULL,
	run      TEXT NOT NULL,
	task     TEXT NOT NULL,
	grp      TEXT NOT NULL DEFAULT '',
	doer     TEXT NOT NULL DEFAULT '{}',
	starter  TEXT NOT NULL DEFAULT '',
	started  TEXT NOT NULL,
	ended    TEXT NOT NULL DEFAULT '',
	outcome  TEXT NOT NULL DEFAULT '',
	steps    INTEGER NOT NULL DEFAULT 0,
	usd      REAL NOT NULL DEFAULT 0,
	activity TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (ws, run)
);
CREATE INDEX IF NOT EXISTS task_run_records_task ON task_run_records (ws, task, started);
CREATE INDEX IF NOT EXISTS task_run_records_plan ON task_run_records (ws, grp, started);
`

// taskRunRecordsMost is how many runs one read answers.
const taskRunRecordsMost = 100

// OpenTaskRunRecord keeps r as a run that has started. A run already kept is
// left as it was.
func (st *Store) OpenTaskRunRecord(r factory.TaskRunRecord) error {
	doer, err := json.Marshal(r.Doer)
	if err != nil {
		return err
	}
	return st.wsTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT OR IGNORE INTO task_run_records (ws, run, task, grp, doer, starter, started, activity) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			r.WS, r.ID, r.Task, r.Group, string(doer), r.StartedBy, r.StartedAt, r.StartedAt)
		return err
	})
}

// CloseTaskRunRecord ends run in ws at ended with outcome, steps, usd and its
// last activity. A run already closed keeps its first close.
func (st *Store) CloseTaskRunRecord(ws, run, ended, outcome string, steps int, usd float64, activity string) error {
	return st.wsTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE task_run_records SET ended = ?, outcome = ?, steps = MAX(steps, ?), usd = MAX(usd, ?),
			activity = CASE WHEN ? = '' THEN activity ELSE ? END WHERE ws = ? AND run = ? AND ended = ''`,
			ended, outcome, steps, usd, activity, activity, ws, run)
		return err
	})
}

// CloseOpenTaskRunRecords ends every run of task in ws still open that
// started before startedBefore (every one, when it is empty), at ended (its
// last sign of life) with outcome, spent at least usd. The sweep calls it for
// a run a restart cut off, that stopped reporting, or whose close never came.
func (st *Store) CloseOpenTaskRunRecords(ws, task, outcome string, usd float64, ended, startedBefore string) error {
	return st.wsTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE task_run_records SET outcome = ?, usd = MAX(usd, ?), ended = ?, activity = ?
			WHERE ws = ? AND task = ? AND ended = '' AND (? = '' OR started < ?)`, outcome, usd, ended, ended, ws, task, startedBefore, startedBefore)
		return err
	})
}

// OpenTaskRunRecords are ws's runs that have not ended, oldest first.
func (st *Store) OpenTaskRunRecords(ws string) ([]factory.TaskRunRecord, error) {
	note("OpenTaskRunRecords")
	return st.taskRunRecords(`WHERE ws = ? AND ended = ''`, ws)
}

// TaskRunRecords are task's runs in ws, newest first.
func (st *Store) TaskRunRecords(ws, task string) ([]factory.TaskRunRecord, error) {
	note("TaskRunRecords")
	return st.taskRunRecords(`WHERE ws = ? AND task = ?`, ws, task)
}

// PlanRunRecords are the runs of group's tasks in ws, newest first.
func (st *Store) PlanRunRecords(ws, group string) ([]factory.TaskRunRecord, error) {
	note("PlanRunRecords")
	return st.taskRunRecords(`WHERE ws = ? AND grp = ?`, ws, group)
}

func (st *Store) taskRunRecords(where string, args ...any) ([]factory.TaskRunRecord, error) {
	out := []factory.TaskRunRecord{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	// A deleted task's runs are not read (they come back with the task).
	rows, err := db.Query(`SELECT ws, run, task, grp, doer, starter, started, ended, outcome, steps, usd, activity FROM task_run_records `+
		where+` AND NOT EXISTS (SELECT 1 FROM task_deletions d WHERE d.ws = task_run_records.ws AND d.id = task_run_records.task)
		ORDER BY started DESC, rowid DESC LIMIT ?`, append(args, taskRunRecordsMost)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r factory.TaskRunRecord
		var doer string
		if err := rows.Scan(&r.WS, &r.ID, &r.Task, &r.Group, &doer, &r.StartedBy, &r.StartedAt, &r.EndedAt, &r.Outcome, &r.Steps, &r.USD, &r.LastActivityAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(doer), &r.Doer)
		if r.EndedAt != "" {
			begin, berr := time.Parse(time.RFC3339Nano, r.StartedAt)
			end, eerr := time.Parse(time.RFC3339Nano, r.EndedAt)
			if berr == nil && eerr == nil && end.After(begin) {
				r.DurationS = int(end.Sub(begin) / time.Second)
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
