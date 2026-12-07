package store

import (
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// HandToJob carries task from of ws, its whole thread with who read and
// follows it, onto task to (a Factory job's task) and forgets from: the task
// was handed to that job, so it is never listed beside it. A run of from is
// forgotten; a task is handed only when nothing runs it.
func (w TaskWrite) HandToJob(ws, from, to string) error {
	rows, err := w.tx.Query(`SELECT seq, doc FROM task_events WHERE ws = ? AND task = ? ORDER BY seq`, ws, from)
	if err != nil {
		return err
	}
	type kept struct {
		seq int64
		doc string
	}
	var moved []kept
	for rows.Next() {
		var k kept
		if err := rows.Scan(&k.seq, &k.doc); err != nil {
			rows.Close()
			return err
		}
		moved = append(moved, k)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, k := range moved {
		var e factory.WorkstreamTaskEvent
		if err := json.Unmarshal([]byte(k.doc), &e); err != nil {
			return err
		}
		e.Task = to
		doc, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := w.tx.Exec(`UPDATE task_events SET task = ?, doc = ? WHERE seq = ?`, to, string(doc), k.seq); err != nil {
			return err
		}
	}
	for _, q := range []string{`UPDATE OR IGNORE task_reads SET task = ? WHERE ws = ? AND task = ?`, `UPDATE OR IGNORE task_follows SET task = ? WHERE ws = ? AND task = ?`} {
		if _, err := w.tx.Exec(q, to, ws, from); err != nil {
			return err
		}
	}
	for _, q := range []string{`DELETE FROM tasks WHERE ws = ? AND id = ?`, `DELETE FROM task_reads WHERE ws = ? AND task = ?`, `DELETE FROM task_follows WHERE ws = ? AND task = ?`, `DELETE FROM task_runs WHERE ws = ? AND task = ?`} {
		if _, err := w.tx.Exec(q, ws, from); err != nil {
			return err
		}
	}
	return deleteResource(w.tx, SessionKind, TaskSessionID(ws, from))
}
