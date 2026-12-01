package store

import (
	"database/sql"
	"encoding/json"
)

const orgAgentUnfurlSchema = `
CREATE TABLE IF NOT EXISTS org_agent_unfurl_dismissals (
	person TEXT NOT NULL,
	turn TEXT NOT NULL,
	PRIMARY KEY (person, turn)
);
`

// DismissOrgAgentUnfurl keeps the sender's dismissal against the immutable
// message turn so it follows the conversation if moved to another space.
func (st *Store) DismissOrgAgentUnfurl(person, turn string, expected int) error {
	return st.wsTx(func(tx *sql.Tx) error {
		var dismissed bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM org_agent_unfurl_dismissals WHERE person = ? AND turn = ?)`, person, turn).Scan(&dismissed); err != nil {
			return err
		}
		rev := 0
		if dismissed {
			rev = 1
		}
		if rev != expected {
			return ErrPartStale
		}
		if dismissed {
			return nil
		}
		_, err := tx.Exec(`INSERT INTO org_agent_unfurl_dismissals (person, turn) VALUES (?, ?)`, person, turn)
		return err
	})
}

func (st *Store) OrgAgentUnfurlDismissals(person string, turns []string) (map[string]bool, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil || len(turns) == 0 {
		return nil, err
	}
	ids, err := json.Marshal(turns)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT turn FROM org_agent_unfurl_dismissals
		WHERE person = ? AND turn IN (SELECT value FROM json_each(?))`, person, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var turn string
		if err := rows.Scan(&turn); err != nil {
			return nil, err
		}
		out[turn] = true
	}
	return out, rows.Err()
}
