package store

import (
	"database/sql"
	"errors"
)

const orgTeamLimitSchema = `
CREATE TABLE IF NOT EXISTS org_team_limits (
	team TEXT PRIMARY KEY,
	week_usd REAL,
	revision INTEGER NOT NULL
);`

// ErrOrgTeamLimitRevision says the limit changed since the caller read it.
var ErrOrgTeamLimitRevision = errors.New("team limit revision has changed")

// OrgTeamLimit answers a team's weekly limit, nil when it has none, and the
// revision a write must name.
func (st *Store) OrgTeamLimit(team string) (*float64, int, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, 0, err
	}
	var usd sql.NullFloat64
	var revision int
	err = db.QueryRow("SELECT week_usd, revision FROM org_team_limits WHERE team=?", team).Scan(&usd, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil || !usd.Valid {
		return nil, revision, err
	}
	return &usd.Float64, revision, nil
}

// SetOrgTeamLimit replaces a team's weekly limit when revision is the one
// stored; nil clears it.
func (st *Store) SetOrgTeamLimit(team string, revision int, usd *float64) (int, error) {
	next := 0
	err := st.wsTx(func(tx *sql.Tx) error {
		var cur int
		err := tx.QueryRow("SELECT revision FROM org_team_limits WHERE team=?", team).Scan(&cur)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if cur != revision {
			return ErrOrgTeamLimitRevision
		}
		next = cur + 1
		var value any
		if usd != nil {
			value = *usd
		}
		_, err = tx.Exec(`INSERT INTO org_team_limits(team, week_usd, revision) VALUES (?,?,?)
			ON CONFLICT(team) DO UPDATE SET week_usd=excluded.week_usd, revision=excluded.revision`, team, value, next)
		return err
	})
	return next, err
}
