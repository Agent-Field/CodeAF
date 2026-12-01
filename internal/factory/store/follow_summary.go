package store

import (
	"database/sql"
	"errors"
	"time"
)

const followSummarySchema = `
CREATE TABLE IF NOT EXISTS follow_summaries (
	id TEXT PRIMARY KEY,
	ws TEXT NOT NULL,
	task TEXT NOT NULL,
	person TEXT NOT NULL,
	rev INTEGER NOT NULL,
	model TEXT NOT NULL,
	expires TEXT NOT NULL,
	usd REAL NOT NULL,
	state TEXT NOT NULL DEFAULT 'quoted',
	prose TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS follow_summary_once
	ON follow_summaries(ws, task, person, rev) WHERE state != 'quoted';
`

var ErrSummaryQuote = errors.New("approve a current quote for this item revision")
var ErrSummaryBudget = errors.New("the daily summary spending limit has been reached")
var ErrSummaryPending = errors.New("a summary was already started for this revision")

type FollowSummary struct {
	ID, WS, Object, Person, Model, Prose string
	Rev                                  int
	USD                                  float64
}

func summaryRevision(tx *sql.Tx, q FollowSummary) error {
	var actual int
	var err error
	if q.Object == q.WS {
		err = tx.QueryRow(`SELECT w.rev FROM workstreams w
			JOIN object_follows f ON f.ws=w.id AND f.object=w.id AND f.kind='project' AND f.person=?
			WHERE w.id=?`, q.Person, q.WS).Scan(&actual)
	} else {
		err = tx.QueryRow(`SELECT tasks.rev FROM tasks
			JOIN task_follows f ON f.ws=tasks.ws AND f.task=tasks.id AND f.person=?
			WHERE tasks.ws=? AND tasks.id=? AND NOT EXISTS
			(SELECT 1 FROM task_deletions d WHERE d.ws=tasks.ws AND d.id=tasks.id)`, q.Person, q.WS, q.Object).Scan(&actual)
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrTaskGone
	case err != nil:
		return err
	case actual != q.Rev:
		return ErrTaskStale
	}
	return nil
}

func (st *Store) QuoteFollowSummary(q FollowSummary, now, expires time.Time) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if err := summaryRevision(tx, q); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM follow_summaries WHERE state='quoted' AND expires <= ?`, summaryTime(now)); err != nil {
			return err
		}
		// Keep one outstanding quote per viewer and item.
		if _, err := tx.Exec(`DELETE FROM follow_summaries WHERE ws=? AND task=? AND person=? AND state='quoted'`, q.WS, q.Object, q.Person); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO follow_summaries (id,ws,task,person,rev,model,expires,usd)
			VALUES (?,?,?,?,?,?,?,?)`, q.ID, q.WS, q.Object, q.Person, q.Rev, q.Model, summaryTime(expires), q.USD)
		return err
	})
}

func summaryTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }

// ReserveFollowSummary consumes the exact quote and records the maximum cost in
// the spend ledger before a paid request. A crash leaves it reserved and
// prevents a retry from paying again for the same item revision.
func (st *Store) ReserveFollowSummary(q FollowSummary, now time.Time, cap float64, check func(FollowSummary) error) (FollowSummary, error) {
	err := st.wsTx(func(tx *sql.Tx) error {
		if err := summaryRevision(tx, q); err != nil {
			return err
		}
		var state, expires string
		err := tx.QueryRow(`SELECT state,expires,model,usd,prose FROM follow_summaries
			WHERE id=? AND ws=? AND task=? AND person=? AND rev=?`, q.ID, q.WS, q.Object, q.Person, q.Rev).
			Scan(&state, &expires, &q.Model, &q.USD, &q.Prose)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return ErrSummaryQuote
		case err != nil:
			return err
		case state == "done":
			return nil
		case state != "quoted":
			return ErrSummaryPending
		case expires <= summaryTime(now):
			return ErrSummaryQuote
		}
		// An approved quote for already summarized work returns the retained
		// receipt without spending again, even after a client lost its ID.
		err = tx.QueryRow(`SELECT model, usd, prose FROM follow_summaries
			WHERE ws=? AND task=? AND person=? AND rev=? AND state='done'`, q.WS, q.Object, q.Person, q.Rev).
			Scan(&q.Model, &q.USD, &q.Prose)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var used float64
		day := now.UTC().Truncate(24 * time.Hour).Format("2006-01-02")
		if err := tx.QueryRow(`SELECT coalesce(sum(usd),0) FROM spend WHERE by=? AND chat='follow_summary' AND substr(at,1,10)=?`, q.Person, day).Scan(&used); err != nil {
			return err
		}
		if used+q.USD > cap {
			return ErrSummaryBudget
		}
		if err := check(q); err != nil {
			return err
		}
		result, err := tx.Exec(`UPDATE OR IGNORE follow_summaries SET state='pending' WHERE id=?`, q.ID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrSummaryPending
		}
		_, err = tx.Exec(`INSERT INTO spend (ws,at,by,usd,job,chat,key,asker) VALUES (?,?,?,?,0,'follow_summary',?,'')`,
			q.WS, now.UTC().Format(time.RFC3339Nano), q.Person, q.USD, q.ID)
		return err
	})
	return q, err
}

// SettleFollowSummary stores the receipt and adjusts its reservation together.
func (st *Store) SettleFollowSummary(q FollowSummary) error {
	return st.wsTx(func(tx *sql.Tx) error {
		state := "done"
		if q.Prose == "" {
			state = "failed"
		}
		result, err := tx.Exec(`UPDATE follow_summaries SET state=?, model=?, prose=?, usd=? WHERE id=? AND state='pending'`,
			state, q.Model, q.Prose, q.USD, q.ID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrSummaryPending
		}
		_, err = tx.Exec(`UPDATE spend SET usd=? WHERE ws=? AND key=?`, q.USD, q.WS, q.ID)
		return err
	})
}

func (st *Store) FollowSummaryCurrent(q FollowSummary) bool {
	return st.wsTx(func(tx *sql.Tx) error { return summaryRevision(tx, q) }) == nil
}
