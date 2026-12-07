package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgTeamStateSchema = `
CREATE TABLE IF NOT EXISTS org_team_follows (
	team TEXT NOT NULL,
	person TEXT NOT NULL,
	following INTEGER NOT NULL,
	revision INTEGER NOT NULL,
	PRIMARY KEY (team, person)
);`

var ErrOrgTeamFollowRevision = errors.New("team follow revision has changed")

func (st *Store) OrgTeamFollow(team, person string) (factory.OrgTeamFollow, error) {
	var out factory.OrgTeamFollow
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	err = db.QueryRow("SELECT following, revision FROM org_team_follows WHERE team=? AND person=?", team, person).
		Scan(&out.Following, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return out, err
}

func (st *Store) SetOrgTeamFollow(team, person string, revision int, following bool) (factory.OrgTeamFollow, error) {
	var out factory.OrgTeamFollow
	err := st.wsTx(func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT revision FROM org_team_follows WHERE team=? AND person=?", team, person).Scan(&out.Revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if out.Revision != revision {
			return ErrOrgTeamFollowRevision
		}
		out.Following, out.Revision = following, revision+1
		_, err = tx.Exec(`INSERT INTO org_team_follows(team,person,following,revision) VALUES (?,?,?,?)
			ON CONFLICT(team,person) DO UPDATE SET following=excluded.following, revision=excluded.revision`, team, person, following, out.Revision)
		return err
	})
	return out, err
}

func addSpendTeam(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('spend') WHERE name='team')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE spend ADD COLUMN team TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS spend_team ON spend(team,at) WHERE team <> ''"); err != nil {
		return err
	}
	return tx.Commit()
}

func (st *Store) OrgTeamSpend(team string, from, to time.Time) (float64, error) {
	var usd float64
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	err = db.QueryRow(`SELECT coalesce(sum(usd),0) FROM spend WHERE team=? AND team <> ''
		AND at>=? AND at<?`, team,
		from.UTC().Format("2006-01-02T15:04:05"), to.UTC().Format("2006-01-02T15:04:05")).Scan(&usd)
	return usd, err
}
