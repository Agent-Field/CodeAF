package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const taskAskTimingSchema = `
CREATE TABLE IF NOT EXISTS task_ask_timings (
	ws TEXT NOT NULL,
	task TEXT NOT NULL,
	task_owner TEXT NOT NULL,
	order_id TEXT NOT NULL,
	asked_at TEXT NOT NULL,
	elapsed_ns INTEGER NOT NULL,
	PRIMARY KEY (ws, task)
);
CREATE INDEX IF NOT EXISTS task_ask_timing_cohort ON task_ask_timings(ws, task_owner, order_id, asked_at);
`

func taskTimingOwner(t factory.WorkstreamTask) string {
	return t.Owner.Kind + ":" + factory.NormalizeHandle(t.Owner.ID)
}

// ObserveTaskAsk keeps the time from a real run start to its first own Ask.
// Called in the transaction which puts the Ask on the task.
func (w TaskWrite) ObserveTaskAsk(t factory.WorkstreamTask, askedAt time.Time) error {
	var started string
	err := w.tx.QueryRow(`SELECT started FROM task_runs WHERE ws=? AND task=? AND queued=0 AND resumes=0 AND answered=0`, t.WS, t.ID).Scan(&started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	begin, err := time.Parse(time.RFC3339Nano, started)
	if err != nil || !askedAt.After(begin) {
		return nil
	}
	_, err = w.tx.Exec(`INSERT OR IGNORE INTO task_ask_timings (ws,task,task_owner,order_id,asked_at,elapsed_ns)
		VALUES (?,?,?,?,?,?)`, t.WS, t.ID, taskTimingOwner(t), t.CameFrom.OrderID, askedAt.UTC().Format(time.RFC3339Nano), int64(askedAt.Sub(begin)))
	return err
}

// TaskAskTimings reads the latest distinct tasks for the same owner and
// standing order (or ad hoc work) within this workstream.
func (st *Store) TaskAskTimings(t factory.WorkstreamTask) ([]time.Duration, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT elapsed_ns FROM task_ask_timings
		WHERE ws=? AND task_owner=? AND order_id=? AND task<>? ORDER BY asked_at DESC LIMIT 32`,
		t.WS, taskTimingOwner(t), t.CameFrom.OrderID, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []time.Duration
	for rows.Next() {
		var elapsed time.Duration
		if err := rows.Scan(&elapsed); err != nil {
			return nil, err
		}
		samples = append(samples, elapsed)
	}
	return samples, rows.Err()
}
