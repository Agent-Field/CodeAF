package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// addFollowStart records when each follow started, on both follow tables.
func addFollowStart(db *sql.DB) error {
	for _, table := range []string{"task_follows", "object_follows"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('` + table + `') WHERE name='followed_at'`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN followed_at TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

func addTaskFollowRevision(db *sql.DB) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('task_follows') WHERE name='rev'`).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE task_follows ADD COLUMN rev INTEGER`)
	return err
}

type TaskFollowPosition struct {
	FollowedRev *int
	Read        int64
	// FollowedAt is when the viewer started following (RFC 3339), empty on a
	// follow kept before the time was recorded.
	FollowedAt string
}

// addFollowStartedAt keeps when each follow began. A follow made before the
// column existed keeps NULL and reads as unknown, never as now.
func addFollowStartedAt(db *sql.DB) error {
	for _, table := range []string{"task_follows", "object_follows"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name='followed_at'`, table).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN followed_at TEXT`); err != nil {
			return err
		}
	}
	return nil
}

func (st *Store) TaskFollowPositions(ws, person string) (map[string]TaskFollowPosition, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT f.task, f.rev, COALESCE(r.seq,0), COALESCE(f.followed_at,'')
		FROM task_follows f LEFT JOIN task_reads r ON r.ws=f.ws AND r.task=f.task AND r.person=f.person
		WHERE f.ws=? AND f.person=?`, ws, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TaskFollowPosition{}
	for rows.Next() {
		var id string
		var pos TaskFollowPosition
		if err := rows.Scan(&id, &pos.FollowedRev, &pos.Read, &pos.FollowedAt); err != nil {
			return nil, err
		}
		out[id] = pos
	}
	return out, rows.Err()
}

func (st *Store) SetTaskFollowingAt(ws, task, person string, on bool, expected int) error {
	return st.wsTx(func(tx *sql.Tx) error {
		var actual int
		err := tx.QueryRow(`SELECT rev FROM tasks WHERE ws=? AND id=? AND NOT EXISTS
			(SELECT 1 FROM task_deletions WHERE ws=tasks.ws AND id=tasks.id)`, ws, task).Scan(&actual)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTaskGone
		}
		if err != nil {
			return err
		}
		if actual != expected {
			return ErrTaskStale
		}
		return setTaskFollowing(tx, ws, task, person, on, st.now())
	})
}

func (st *Store) VisibleTaskFollowChanges(ws, task, person string) ([]factory.WorkstreamTaskEvent, error) {
	out := []factory.WorkstreamTaskEvent{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	rows, err := db.Query(`SELECT e.doc FROM task_events e
		JOIN task_follows f ON f.ws=e.ws AND f.task=e.task AND f.person=?
		LEFT JOIN task_reads r ON r.ws=f.ws AND r.task=f.task AND r.person=f.person
		WHERE e.ws=? AND e.task=? AND e.seq>f.seq AND e.seq>COALESCE(r.seq,0)
		ORDER BY e.seq DESC LIMIT 100`, person, ws, task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var event factory.WorkstreamTaskEvent
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &event); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}
