package store

import (
	"database/sql"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const afiTurnEffectsSchema = afiExternalTurnSchema + `
CREATE TABLE IF NOT EXISTS afi_turn_documents (
	ws TEXT NOT NULL,
	file TEXT NOT NULL,
	page TEXT NOT NULL,
	version INTEGER NOT NULL,
	PRIMARY KEY(ws,file)
);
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
CREATE TABLE IF NOT EXISTS afi_turn_files (
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	chat TEXT NOT NULL,
	turn TEXT NOT NULL,
	file TEXT NOT NULL,
	kind TEXT NOT NULL,
	rev INTEGER NOT NULL,
	deadline TEXT NOT NULL,
	PRIMARY KEY(ws, person, chat, turn, file)
);
`

func (w TaskWrite) RecordTurnTask(t factory.WorkstreamTask, person, chat, turn string, deadline time.Time) error {
	_, err := w.tx.Exec(`INSERT INTO afi_turn_tasks (ws, person, chat, turn, task, rev, deadline) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.WS, person, chat, turn, t.ID, t.Rev, deadline.Format(time.RFC3339Nano))
	return err
}

type TurnReceipt struct {
	Kind      string
	ID        string
	Rev       int
	UndoUntil time.Time
	External  *TurnExternalObject
}

func (st *Store) TurnEffects(ws, person, chat, turn string) ([]TurnReceipt, error) {
	out := []TurnReceipt{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	rows, err := db.Query(`SELECT task, 'task', rev, deadline, rowid, '', '', '', '', 0 FROM afi_turn_tasks WHERE ws=? AND person=? AND chat=? AND turn=?
		UNION ALL SELECT file, kind, rev, deadline, rowid, '', '', '', '', 0 FROM afi_turn_files WHERE ws=? AND person=? AND chat=? AND turn=?
		UNION ALL SELECT id, 'external', 1, deadline, rowid, provider, connection, object_id, provider_rev, supports_undo FROM afi_turn_external
			WHERE ws=? AND person=? AND chat=? AND turn=?
		ORDER BY deadline, 5, 1`, ws, person, chat, turn, ws, person, chat, turn, ws, person, chat, turn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e := TurnReceipt{}
		var deadline string
		var order int
		var external TurnExternalObject
		if err := rows.Scan(&e.ID, &e.Kind, &e.Rev, &deadline, &order, &external.Provider,
			&external.ConnectionID, &external.ObjectID, &external.ProviderRevision, &external.SupportsUndo); err != nil {
			return nil, err
		}
		if e.Kind == "external" {
			e.External = &external
		}
		e.UndoUntil, err = time.Parse(time.RFC3339Nano, deadline)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type FileCreationReceipt struct {
	Person, Chat, Turn string
	UndoUntil          time.Time
	DocumentVersion    *int
}

func (r FileCreationReceipt) record(tx *sql.Tx, f factory.WorkstreamFile) error {
	_, err := tx.Exec(`INSERT INTO afi_turn_files (ws, person, chat, turn, file, kind, rev, deadline) VALUES (?,?,?,?,?,?,?,?)`,
		f.WS, r.Person, r.Chat, r.Turn, f.ID, f.Kind, f.Rev, r.UndoUntil.Format(time.RFC3339Nano))
	if err == nil && r.DocumentVersion != nil {
		_, err = tx.Exec(`INSERT INTO afi_turn_documents (ws,file,page,version) VALUES (?,?,?,?)`,
			f.WS, f.ID, f.PageID, *r.DocumentVersion)
	}
	return err
}

type TurnCreation struct {
	WS, Person, Chat, Turn, ID, Kind string
	Rev                              int
	Deadline                         time.Time
}

func (r TurnCreation) record(tx *sql.Tx) error {
	_, err := tx.Exec(`INSERT INTO afi_turn_files (ws,person,chat,turn,file,kind,rev,deadline) VALUES (?,?,?,?,?,?,?,?)`,
		r.WS, r.Person, r.Chat, r.Turn, r.ID, r.Kind, r.Rev, r.Deadline.Format(time.RFC3339Nano))
	return err
}

func (o OrderWrite) RecordTurnCreation(r TurnCreation) error { return r.record(o.tx) }

func (o OrderWrite) RequireProjectRevision(id string, rev int) error {
	var current int
	if err := o.tx.QueryRow(`SELECT rev FROM workstreams WHERE id=?`, id).Scan(&current); err != nil {
		return err
	}
	if rev != current {
		return ErrTaskStale
	}
	return nil
}
