package store

import (
	"database/sql"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// repo_keepers is who last turned each repository on ([factory.RepoKeep]),
// keyed by its name in lower case.
const repoKeepersSchema = `CREATE TABLE IF NOT EXISTS repo_keepers (
	repo TEXT PRIMARY KEY, handle TEXT NOT NULL, at TEXT NOT NULL
)`

// KeepRepos records by as the keeper of each repository, turned on at at.
func (st *Store) KeepRepos(repos []string, by string, at time.Time) error {
	by = factory.NormalizeHandle(by)
	if len(repos) == 0 || by == "" {
		return nil
	}
	return st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(repoKeepersSchema); err != nil {
			return err
		}
		for _, repo := range repos {
			key := strings.ToLower(strings.TrimSpace(repo))
			if key == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO repo_keepers (repo,handle,at) VALUES (?,?,?)
				ON CONFLICT(repo) DO UPDATE SET handle=excluded.handle, at=excluded.at`, key, by, at.UTC().Format(time.RFC3339Nano)); err != nil {
				return err
			}
		}
		return nil
	})
}

// RepoKeepers is every kept repository's keeper, by its name in lower case.
func (st *Store) RepoKeepers() (map[string]factory.RepoKeep, error) {
	out := map[string]factory.RepoKeep{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='repo_keepers'").Scan(&found); err != nil || found == 0 {
		return out, err
	}
	rows, err := db.Query("SELECT repo, handle, at FROM repo_keepers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var repo, handle, at string
		if err := rows.Scan(&repo, &handle, &at); err != nil {
			return nil, err
		}
		when, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			continue
		}
		out[repo] = factory.RepoKeep{By: handle, At: when}
	}
	return out, rows.Err()
}
