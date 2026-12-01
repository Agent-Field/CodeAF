package store

import (
	"database/sql"
	"errors"
	"time"
)

const afiPlanningSchema = `
CREATE TABLE IF NOT EXISTS afi_planning_quotes (
	id TEXT PRIMARY KEY,
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	chat TEXT NOT NULL,
	seq INTEGER NOT NULL,
	prefs_rev INTEGER NOT NULL,
	digest TEXT NOT NULL,
	model TEXT NOT NULL,
	usd REAL NOT NULL,
	expires TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'quoted'
);
CREATE UNIQUE INDEX IF NOT EXISTS afi_planning_seat_quote
	ON afi_planning_quotes(ws,person,chat) WHERE state='quoted';
`

var ErrAfiPlanningQuote = errors.New("approve a current quote for this exact planning message")

type AfiPlanningQuote struct {
	ID, WS, Person, Chat, Digest, Model string
	Seq, PrefsRev                       int
	USD                                 float64
	Expires                             time.Time
}

func (st *Store) QuoteAfiPlanning(q AfiPlanningQuote, now time.Time) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if err := (TaskWrite{tx: tx}).CheckAfiSettingRevision(q.WS, q.Person, "preferences", q.PrefsRev); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM afi_planning_quotes WHERE state='quoted' AND
			(expires<=? OR (ws=? AND person=? AND chat=?))`, summaryTime(now), q.WS, q.Person, q.Chat); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO afi_planning_quotes (id,ws,person,chat,seq,prefs_rev,digest,model,usd,expires)
			VALUES (?,?,?,?,?,?,?,?,?,?)`, q.ID, q.WS, q.Person, q.Chat, q.Seq, q.PrefsRev, q.Digest, q.Model, q.USD, summaryTime(q.Expires))
		return err
	})
}

// ReserveAfiPlanning records the quote's full ceiling before any model call.
// A restart cannot release an ambiguous reservation or admit the quote again.
func (st *Store) ReserveAfiPlanning(q AfiPlanningQuote, now time.Time, check func(float64) error) (AfiPlanningQuote, error) {
	err := st.wsTx(func(tx *sql.Tx) error {
		if err := (TaskWrite{tx: tx}).CheckAfiSettingRevision(q.WS, q.Person, "preferences", q.PrefsRev); err != nil {
			return err
		}
		var expires string
		err := tx.QueryRow(`SELECT usd,expires FROM afi_planning_quotes WHERE id=? AND ws=? AND person=? AND chat=? AND
			seq=? AND prefs_rev=? AND digest=? AND model=? AND expires>? AND state='quoted'`,
			q.ID, q.WS, q.Person, q.Chat, q.Seq, q.PrefsRev, q.Digest, q.Model, summaryTime(now)).Scan(&q.USD, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAfiPlanningQuote
		}
		if err != nil {
			return err
		}
		q.Expires, err = time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return err
		}
		if err := check(q.USD); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE afi_planning_quotes SET state='pending' WHERE id=?`, q.ID); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO spend (ws,at,by,usd,job,chat,key,asker,team)
			VALUES (?,?,?,?,0,'afi_planning',?,'',coalesce((SELECT json_extract(doc,'$.owner.id')
			FROM workstreams WHERE id=? AND json_extract(doc,'$.owner.kind')='team'), ''))`,
			q.WS, now.UTC().Format(time.RFC3339Nano), q.Person, q.USD, q.ID, q.WS)
		return err
	})
	return q, err
}

func (st *Store) SettleAfiPlanning(q AfiPlanningQuote, spent float64) error {
	return st.wsTx(func(tx *sql.Tx) error {
		result, err := tx.Exec(`UPDATE afi_planning_quotes SET state='settled' WHERE id=? AND ws=? AND state='pending'`, q.ID, q.WS)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		_, err = tx.Exec(`UPDATE spend SET usd=? WHERE ws=? AND key=?`, spent, q.WS, q.ID)
		return err
	})
}
