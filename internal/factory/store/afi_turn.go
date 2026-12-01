package store

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const afiTurnEffectsSchema = `
CREATE TABLE IF NOT EXISTS afi_turn_tasks (
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	chat TEXT NOT NULL,
	turn TEXT NOT NULL,
	task TEXT NOT NULL,
	rev INTEGER NOT NULL,
	deadline TEXT NOT NULL,
	PRIMARY KEY(ws, person, chat, turn, task)
);
`

func (w TaskWrite) RecordTurnTask(t factory.WorkstreamTask, person, chat, turn string, deadline time.Time) error {
	_, err := w.tx.Exec(`INSERT INTO afi_turn_tasks (ws, person, chat, turn, task, rev, deadline) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.WS, person, chat, turn, t.ID, t.Rev, deadline.Format(time.RFC3339Nano))
	return err
}

type TurnTaskReceipt struct {
	ID        string
	Rev       int
	UndoUntil time.Time
}

func (st *Store) TurnTaskEffects(ws, person, chat, turn string) ([]TurnTaskReceipt, error) {
	out := []TurnTaskReceipt{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	rows, err := db.Query(`SELECT task, rev, deadline FROM afi_turn_tasks WHERE ws=? AND person=? AND chat=? AND turn=? ORDER BY rowid`, ws, person, chat, turn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e := TurnTaskReceipt{}
		var deadline string
		if err := rows.Scan(&e.ID, &e.Rev, &deadline); err != nil {
			return nil, err
		}
		e.UndoUntil, err = time.Parse(time.RFC3339Nano, deadline)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
