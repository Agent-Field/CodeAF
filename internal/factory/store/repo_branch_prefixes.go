package store

import (
	"database/sql"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// repo_branch_prefixes is the start of every new job branch on a repository
// ([factory.RepoBranchPrefix]), keyed by its name in lower case, with the
// operator who set it and when. A repository with no row uses the default.
const repoBranchPrefixesSchema = `CREATE TABLE IF NOT EXISTS repo_branch_prefixes (
	repo TEXT PRIMARY KEY, prefix TEXT NOT NULL, handle TEXT NOT NULL, at TEXT NOT NULL
)`

// SetRepoBranchPrefix keeps prefix as repo's job branch prefix, set by by at
// at; "" removes it. The caller has checked prefix ([factory.RepoBranchPrefix]).
func (st *Store) SetRepoBranchPrefix(repo, prefix, by string, at time.Time) error {
	key := strings.ToLower(strings.TrimSpace(repo))
	if key == "" {
		return nil
	}
	return st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(repoBranchPrefixesSchema); err != nil {
			return err
		}
		if prefix == "" {
			_, err := tx.Exec(`DELETE FROM repo_branch_prefixes WHERE repo=?`, key)
			return err
		}
		_, err := tx.Exec(`INSERT INTO repo_branch_prefixes (repo,prefix,handle,at) VALUES (?,?,?,?)
			ON CONFLICT(repo) DO UPDATE SET prefix=excluded.prefix, handle=excluded.handle, at=excluded.at`,
			key, prefix, factory.NormalizeHandle(by), at.UTC().Format(time.RFC3339Nano))
		return err
	})
}

// RepoBranchPrefixes is every repository's job branch prefix, by its name in
// lower case. A repository without one is absent.
func (st *Store) RepoBranchPrefixes() (map[string]string, error) {
	out := map[string]string{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='repo_branch_prefixes'").Scan(&found); err != nil || found == 0 {
		return out, err
	}
	rows, err := db.Query("SELECT repo, prefix FROM repo_branch_prefixes")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var repo, prefix string
		if err := rows.Scan(&repo, &prefix); err != nil {
			return nil, err
		}
		out[repo] = prefix
	}
	return out, rows.Err()
}
