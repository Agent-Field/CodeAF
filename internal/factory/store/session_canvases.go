package store

import "database/sql"

// KeepSessionCanvases adds the sources whose material can appear in a session.
func (st *Store) KeepSessionCanvases(session string, canvases []string) error {
	return st.KeepSessionCanvasesIf(session, canvases, nil)
}

// KeepSessionCanvasesIf adds the sources only when allowed answers nil, and
// asks it while holding the lock every grant, share and canvas record change
// takes, so nothing it read can change between its answer and the write. An
// error from allowed writes nothing and is returned as it is. allowed reads
// through the store's ordinary reads, which see what is committed; it must
// not write. A source already kept stays kept: this only ever adds.
func (st *Store) KeepSessionCanvasesIf(session string, canvases []string, allowed func() error) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if allowed != nil {
			if err := allowed(); err != nil {
				return err
			}
		}
		for _, id := range canvases {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO session_canvases (session_id, canvas_id) VALUES (?, ?)`, session, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// SessionCanvases lists the session's sources. An unused or older session has none.
func (st *Store) SessionCanvases(session string) ([]string, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT canvas_id FROM session_canvases WHERE session_id = ?`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
