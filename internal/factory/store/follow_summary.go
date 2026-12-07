package store

import (
	"database/sql"
	"errors"
	"strconv"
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
	Kind                                 string
	Version                              int
	DraftRevision                        *int64
	DraftDigest                          string
	Rev                                  int
	USD                                  float64
}

// Versioned documents have two clocks: their object revision and the
// immutable version whose words were approved. Keep separate cache entries
// even when saving a version did not advance the metadata revision.
func (q FollowSummary) cacheKey() string {
	if q.DraftRevision != nil {
		return q.Object + "@draft:" + strconv.FormatInt(*q.DraftRevision, 10) + ":" + q.DraftDigest
	}
	if q.Version != 0 {
		return q.Object + "@" + strconv.Itoa(q.Version)
	}
	return q.Object
}

func summaryRevision(tx *sql.Tx, q FollowSummary) error {
	var actual int
	var err error
	var page string
	switch q.Kind {
	case "project":
		err = tx.QueryRow(`SELECT w.rev FROM workstreams w
			JOIN object_follows f ON f.ws=w.id AND f.object=w.id AND f.kind='project' AND f.person=?
			WHERE w.id=? AND f.object=?`, q.Person, q.WS, q.Object).Scan(&actual)
	case "page":
		err = tx.QueryRow(`SELECT json_extract(p.value,'$.rev'), f.object
			FROM workstreams w, json_each(w.doc,'$.pages') p
			JOIN object_follows f ON f.ws=w.id AND f.kind='page' AND f.person=?
			WHERE w.id=? AND f.object=? AND json_extract(p.value,'$.id')=f.object`,
			q.Person, q.WS, q.Object).Scan(&actual, &page)
	case "document":
		err = tx.QueryRow(`SELECT d.rev,json_extract(d.doc,'$.page_id')
			FROM workstream_files d JOIN object_follows f ON f.ws=d.ws AND f.object=d.id AND f.person=? AND f.kind='document'
			WHERE d.ws=? AND d.id=? AND json_extract(d.doc,'$.kind')='document' AND json_extract(d.doc,'$.deleted_at') IS NULL`,
			q.Person, q.WS, q.Object).Scan(&actual, &page)
	default:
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
	if page != "" && q.DraftRevision == nil {
		var latest int
		if err := tx.QueryRow(`SELECT coalesce(max(version),0) FROM page_versions WHERE ws=? AND page=?`, q.WS, page).Scan(&latest); err != nil {
			return err
		}
		if latest != q.Version || latest == 0 {
			return ErrTaskStale
		}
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
		if _, err := tx.Exec(`DELETE FROM follow_summaries WHERE ws=? AND task=? AND person=? AND state='quoted'`, q.WS, q.cacheKey(), q.Person); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO follow_summaries (id,ws,task,person,rev,model,expires,usd)
			VALUES (?,?,?,?,?,?,?,?)`, q.ID, q.WS, q.cacheKey(), q.Person, q.Rev, q.Model, summaryTime(expires), q.USD)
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
			WHERE id=? AND ws=? AND task=? AND person=? AND rev=?`, q.ID, q.WS, q.cacheKey(), q.Person, q.Rev).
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
			WHERE ws=? AND task=? AND person=? AND rev=? AND state='done'`, q.WS, q.cacheKey(), q.Person, q.Rev).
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
