package store

import "database/sql"

// KeepSessionCanvases adds the sources whose material can appear in a session.
func (st *Store) KeepSessionCanvases(session string, canvases []string) error {
	return st.wsTx(func(tx *sql.Tx) error {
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
