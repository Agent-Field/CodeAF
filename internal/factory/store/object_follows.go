package store

import (
	"database/sql"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const objectFollowsSchema = `
CREATE TABLE IF NOT EXISTS object_follows (
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	kind TEXT NOT NULL,
	object TEXT NOT NULL,
	rev INTEGER NOT NULL,
	position INTEGER NOT NULL,
	seen_rev INTEGER NOT NULL,
	PRIMARY KEY(ws,person,kind,object)
);
`

type ObjectFollow struct {
	Kind, ID               string
	Rev, Position, SeenRev int
	// FollowedAt is when the person started following; zero when not kept.
	FollowedAt time.Time
}

func (st *Store) ObjectFollows(ws, person string) ([]ObjectFollow, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT kind,object,rev,position,seen_rev,followed_at FROM object_follows WHERE ws=? AND person=? ORDER BY kind,object`, ws, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ObjectFollow
	for rows.Next() {
		var follow ObjectFollow
		var at string
		if err := rows.Scan(&follow.Kind, &follow.ID, &follow.Rev, &follow.Position, &follow.SeenRev, &at); err != nil {
			return nil, err
		}
		follow.FollowedAt = parseFollowedAt(at)
		out = append(out, follow)
	}
	return out, rows.Err()
}

func (st *Store) SetObjectFollow(ws, person, kind, id string, rev int, on, seen bool, current func() (int, int, error)) error {
	return st.wsTx(func(tx *sql.Tx) error {
		actual, position, err := current()
		if err != nil {
			return err
		}
		if actual != rev {
			return ErrTaskStale
		}
		if !on {
			_, err := tx.Exec(`DELETE FROM object_follows WHERE ws=? AND person=? AND kind=? AND object=?`, ws, person, kind, id)
			return err
		}
		_, err = tx.Exec(`INSERT INTO object_follows (ws,person,kind,object,rev,position,seen_rev,followed_at) VALUES (?,?,?,?,?,?,?,`+followedAtSQL+`)
			ON CONFLICT DO UPDATE SET position=excluded.position, seen_rev=excluded.seen_rev WHERE ?`,
			ws, person, kind, id, rev, position, rev, seen)
		return err
	})
}

// FollowObjectFiles reads the already initialized file rows during a follow
// write. It avoids attempting schema setup while holding the writer lock.
func (st *Store) FollowObjectFiles(ws string) (map[string]factory.WorkstreamFile, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	return readFiles(db, ws)
}
