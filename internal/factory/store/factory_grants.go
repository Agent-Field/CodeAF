package store

import "database/sql"

// ── FACTORY GRANTS ─────────────────────────────────────────────────────────
//
// A job's model access at the organization's Factory model door outlives a
// server restart: each grant is kept here with its expiry, whether a limit
// capped it, and the hashes of the job accesses (cfj_…) minted for it. The
// access itself is never kept, only its hash. Ending a grant deletes it and
// its hashes.

// FactoryGrantRow is one job's grant as the door keeps it.
type FactoryGrantRow struct {
	Job int
	// Grant is the grant the runner registered, as the door's JSON.
	Grant string
	// Expires is when the grant ends unless registered again (RFC 3339).
	Expires string
	// Capped is the sentence of the limit that stopped the job and Limit its
	// kind; both empty while the grant is open.
	Capped, Limit string
	// Tokens are the hashes of the job's accesses.
	Tokens []string
}

const factoryGrantsSchema = `
CREATE TABLE IF NOT EXISTS factory_grants (
	job     INTEGER PRIMARY KEY,
	body    TEXT NOT NULL,
	expires TEXT NOT NULL,
	capped  TEXT NOT NULL DEFAULT '',
	lim     TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS factory_grant_tokens (
	hash TEXT PRIMARY KEY,
	job  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS factory_grant_tokens_job ON factory_grant_tokens (job);
`

// SaveFactoryGrant keeps a job's grant, registered or registered again, and
// the hashes of the accesses just minted for it. Registering again opens a capped
// grant and keeps the job's earlier accesses.
func (st *Store) SaveFactoryGrant(row FactoryGrantRow, tokenHashes ...string) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO factory_grants (job, body, expires, capped, lim) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (job) DO UPDATE SET body = excluded.body, expires = excluded.expires, capped = excluded.capped, lim = excluded.lim`,
			row.Job, row.Grant, row.Expires, row.Capped, row.Limit); err != nil {
			return err
		}
		for _, tokenHash := range tokenHashes {
			if tokenHash == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO factory_grant_tokens (hash, job) VALUES (?, ?) ON CONFLICT DO NOTHING`, tokenHash, row.Job); err != nil {
				return err
			}
		}
		return nil
	})
}

// CapFactoryGrant records the limit that stopped a job's grant.
func (st *Store) CapFactoryGrant(job int, words, limit string) error {
	return st.wsTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE factory_grants SET capped = ?, lim = ? WHERE job = ?`, words, limit, job)
		return err
	})
}

// DropFactoryGrant ends a job's grant and every access minted for it.
func (st *Store) DropFactoryGrant(job int) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM factory_grant_tokens WHERE job = ?`, job); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM factory_grants WHERE job = ?`, job)
		return err
	})
}

// FactoryGrants is every kept grant with its access hashes.
func (st *Store) FactoryGrants() ([]FactoryGrantRow, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT job, body, expires, capped, lim FROM factory_grants ORDER BY job`)
	if err != nil {
		return nil, err
	}
	var out []FactoryGrantRow
	at := map[int]int{}
	for rows.Next() {
		var g FactoryGrantRow
		if err := rows.Scan(&g.Job, &g.Grant, &g.Expires, &g.Capped, &g.Limit); err != nil {
			rows.Close()
			return nil, err
		}
		at[g.Job] = len(out)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	tokens, err := db.Query(`SELECT hash, job FROM factory_grant_tokens`)
	if err != nil {
		return nil, err
	}
	defer tokens.Close()
	for tokens.Next() {
		var hash string
		var job int
		if err := tokens.Scan(&hash, &job); err != nil {
			return nil, err
		}
		if i, ok := at[job]; ok {
			out[i].Tokens = append(out[i].Tokens, hash)
		}
	}
	return out, tokens.Err()
}
