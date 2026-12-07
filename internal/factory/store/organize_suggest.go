package store

import (
	"database/sql"
	"errors"
	"time"
)

// A priced pass of Afi's proposed moves (serve/org_organize_suggest.go): the
// quote is kept with a digest of exactly what it would read, reserved in the
// spend ledger at its full price before the model is called, and settled at
// what the call cost.

const organizeSuggestSchema = `
CREATE TABLE IF NOT EXISTS organize_suggest_quotes (
	id TEXT PRIMARY KEY,
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	digest TEXT NOT NULL,
	model TEXT NOT NULL,
	usd REAL NOT NULL,
	expires TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'quoted'
);
CREATE UNIQUE INDEX IF NOT EXISTS organize_suggest_person_quote
	ON organize_suggest_quotes(ws,person) WHERE state='quoted';
`

// ErrOrganizeSuggestQuote is a pass with no current approved quote for
// exactly what it would read.
var ErrOrganizeSuggestQuote = errors.New("approve a current quote for these unfiled chats and files")

// OrganizeSuggestQuote is one quoted pass.
type OrganizeSuggestQuote struct {
	ID, WS, Person, Digest, Model string
	USD                           float64
	Expires                       time.Time
}

func (st *Store) organizeSuggestTx(fn func(*sql.Tx) error) error { return st.wsTx(fn) }

// QuoteOrganizeSuggest keeps q as the person's one outstanding quote.
func (st *Store) QuoteOrganizeSuggest(q OrganizeSuggestQuote, now time.Time) error {
	return st.organizeSuggestTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM organize_suggest_quotes WHERE state='quoted' AND (expires<=? OR (ws=? AND person=?))`,
			summaryTime(now), q.WS, q.Person); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO organize_suggest_quotes (id,ws,person,digest,model,usd,expires) VALUES (?,?,?,?,?,?,?)`,
			q.ID, q.WS, q.Person, q.Digest, q.Model, q.USD, summaryTime(q.Expires))
		return err
	})
}

// ReserveOrganizeSuggest consumes the quote for exactly digest and records its
// full price in the spend ledger before any model call; check refuses it over
// a cap. A crash leaves it reserved, so it is never paid twice.
func (st *Store) ReserveOrganizeSuggest(q OrganizeSuggestQuote, now time.Time, check func(float64) error) (OrganizeSuggestQuote, error) {
	err := st.organizeSuggestTx(func(tx *sql.Tx) error {
		err := tx.QueryRow(`SELECT model,usd FROM organize_suggest_quotes WHERE id=? AND ws=? AND person=? AND digest=? AND expires>? AND state='quoted'`,
			q.ID, q.WS, q.Person, q.Digest, summaryTime(now)).Scan(&q.Model, &q.USD)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrOrganizeSuggestQuote
		}
		if err != nil {
			return err
		}
		if err := check(q.USD); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE organize_suggest_quotes SET state='pending' WHERE id=?`, q.ID); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO spend (ws,at,by,usd,job,chat,key,asker) VALUES (?,?,?,?,0,'organize_suggest',?,'')`,
			q.WS, now.UTC().Format(time.RFC3339Nano), q.Person, q.USD, q.ID)
		return err
	})
	return q, err
}

// SettleOrganizeSuggest keeps what the pass cost in place of its reservation.
// A negative spent (an unconfirmed receipt) keeps the full reservation.
func (st *Store) SettleOrganizeSuggest(q OrganizeSuggestQuote, spent float64) error {
	return st.organizeSuggestTx(func(tx *sql.Tx) error {
		result, err := tx.Exec(`UPDATE organize_suggest_quotes SET state='settled' WHERE id=? AND ws=? AND state='pending'`, q.ID, q.WS)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 || spent < 0 {
			return err
		}
		_, err = tx.Exec(`UPDATE spend SET usd=? WHERE ws=? AND key=?`, spent, q.WS, q.ID)
		return err
	})
}
