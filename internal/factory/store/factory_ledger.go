package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── THE FACTORY LEDGER ─────────────────────────────────────────────────────
//
// Every model call a Factory job makes through the organization's model door
// is one row here. It is a table of its own and NEVER the chat spend table:
// Factory money must not appear in anyone's My space, in a chat's total, or in
// a person's chat limit, and chat money must not appear in a job's budget. The
// two meters share a database file only so one backup holds both.
//
// A row keeps the provider-billed cost (CostUSD) next to the quote the door
// made before the call (QuoteUSD), so a call that cost more than it was quoted
// is visible afterwards and not only at the moment it happened.

// FactoryCall is one metered model call of a Factory job.
type FactoryCall struct {
	At string
	// Job is the Factory job the call was made for, and Step its step or stage.
	Job int
	Run int
	// JobOnly is the excess of reported spend over billed calls at admission.
	// The largest gap in a run counts once against the job, never as a bill.
	JobOnly float64
	Step    string
	Repo    string
	// Role is worker, planner or checker: what the call was doing for the job.
	Role  string
	Model string
	// StartedBy is the handle of the person who started the job, and Team the
	// team the job's work belongs to (empty for none).
	StartedBy string
	Team      string
	// Service is the Factory service that made the call (runner, swe-af, pr-af).
	Service   string
	TokensIn  int
	TokensOut int
	Cached    int
	QuoteUSD  float64
	CostUSD   float64
	// GenerationID is the provider's own receipt id for the call.
	GenerationID string
	// Key is the poster's idempotency key: the same key posted twice is kept once.
	Key string
}

// OverQuote says the provider billed more than the door quoted before the call.
func (c FactoryCall) OverQuote() bool { return c.QuoteUSD > 0 && c.CostUSD > c.QuoteUSD+1e-9 }

const factoryLedgerSchema = `
CREATE TABLE IF NOT EXISTS factory_spend (
	seq        INTEGER PRIMARY KEY AUTOINCREMENT,
	at         TEXT NOT NULL,
	job        INTEGER NOT NULL DEFAULT 0,
	run        INTEGER NOT NULL DEFAULT 0,
	job_only   REAL NOT NULL DEFAULT 0,
	step       TEXT NOT NULL DEFAULT '',
	repo       TEXT NOT NULL DEFAULT '',
	role       TEXT NOT NULL DEFAULT '',
	model      TEXT NOT NULL DEFAULT '',
	started_by TEXT NOT NULL DEFAULT '',
	team       TEXT NOT NULL DEFAULT '',
	service    TEXT NOT NULL DEFAULT '',
	tokens_in  INTEGER NOT NULL DEFAULT 0,
	tokens_out INTEGER NOT NULL DEFAULT 0,
	cached     INTEGER NOT NULL DEFAULT 0,
	quote_usd  REAL NOT NULL DEFAULT 0,
	usd        REAL NOT NULL,
	over_quote INTEGER NOT NULL DEFAULT 0,
	generation TEXT NOT NULL DEFAULT '',
	key        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS factory_spend_at ON factory_spend (at);
CREATE INDEX IF NOT EXISTS factory_spend_job ON factory_spend (job);
CREATE UNIQUE INDEX IF NOT EXISTS factory_spend_key ON factory_spend (key) WHERE key <> '';
`

// Add the run column and separate cleared bills in the same transaction.
// Existing job documents start at run zero. Negative runs count only in totals.
func (st *Store) migrateFactoryLedger(tx *sql.Tx) error {
	var legacy bool
	for _, col := range []struct{ name, kind string }{{"run", "INTEGER"}, {"job_only", "REAL"}} {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('factory_spend') WHERE name=?)`, col.name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec(`ALTER TABLE factory_spend ADD COLUMN ` + col.name + " " + col.kind + ` NOT NULL DEFAULT 0`); err != nil {
				return err
			}
			legacy = legacy || col.name == "run"
		}
	}
	if !legacy {
		return nil
	}
	rows, err := tx.Query(`SELECT DISTINCT job FROM factory_spend WHERE job > 0`)
	if err != nil {
		return err
	}
	defer rows.Close()
	cleared := map[int]time.Time{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return err
		}
		doc, err := st.read(st.ItemPath(id))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		for _, event := range doc.Item.Activity {
			if event.What == factory.EventBroughtBack && event.At.After(cleared[id]) {
				cleared[id] = event.At
			}
		}
		// Activity rolls off. A cleared receipt still proves a lower bound.
		for _, receipt := range doc.Item.ReportReceipts {
			if receipt.Cleared && receipt.At.After(cleared[id]) {
				cleared[id] = receipt.At
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, at := range cleared {
		// Strip the UTC suffix so a fractional second sorts after its whole second.
		cutoff := strings.TrimSuffix(at.UTC().Format(time.RFC3339Nano), "Z")
		if _, err := tx.Exec(`UPDATE factory_spend SET run = -1 WHERE job = ? AND rtrim(at, 'Z') <= ?`, id, cutoff); err != nil {
			return err
		}
	}
	return nil
}

// AddFactoryCall keeps one Factory call, once per key.
func (st *Store) AddFactoryCall(c FactoryCall) error {
	over := 0
	if c.OverQuote() {
		over = 1
	}
	return st.wsTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO factory_spend (at, job, run, job_only, step, repo, role, model, started_by, team, service,
			tokens_in, tokens_out, cached, quote_usd, usd, over_quote, generation, key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			c.At, c.Job, c.Run, c.JobOnly, c.Step, c.Repo, c.Role, c.Model, c.StartedBy, c.Team, c.Service,
			c.TokensIn, c.TokensOut, c.Cached, c.QuoteUSD, c.CostUSD, over, c.GenerationID, c.Key)
		return err
	})
}

// FactoryGroup is what Factory spend is rolled up by.
type FactoryGroup string

const (
	FactoryByJob    FactoryGroup = "job"
	FactoryByRepo   FactoryGroup = "repo"
	FactoryByPerson FactoryGroup = "person"
	FactoryByTeam   FactoryGroup = "team"
)

// column is the ledger column a group reads. An unknown group has none, so no
// caller's word ever reaches the query text.
func (g FactoryGroup) column() (string, bool) {
	switch g {
	case FactoryByJob:
		return "job", true
	case FactoryByRepo:
		return "repo", true
	case FactoryByPerson:
		return "started_by", true
	case FactoryByTeam:
		return "team", true
	}
	return "", false
}

// FactoryTotal is one group's Factory spend: what the provider billed, what
// the door quoted, how many calls, and how many of them cost more than quoted.
type FactoryTotal struct {
	Key       string
	USD       float64
	QuoteUSD  float64
	Calls     int
	OverQuote int
}

// FactoryTotals rolls the Factory ledger up from since (an RFC 3339 time,
// compared as kept: every row is written in UTC) by group, biggest spender
// first. A non-empty startedBy keeps only the jobs that person started.
func (st *Store) FactoryTotals(since string, by FactoryGroup, startedBy string) ([]FactoryTotal, error) {
	col, ok := by.column()
	if !ok {
		return nil, fmt.Errorf("factory spend cannot be grouped by %q", by)
	}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT `+col+`, sum(usd), sum(quote_usd), count(*), sum(over_quote) FROM factory_spend
		WHERE at >= ? AND (? = '' OR started_by = ?) GROUP BY `+col+` ORDER BY sum(usd) DESC, `+col,
		since, startedBy, startedBy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FactoryTotal
	for rows.Next() {
		var key any
		var t FactoryTotal
		if err := rows.Scan(&key, &t.USD, &t.QuoteUSD, &t.Calls, &t.OverQuote); err != nil {
			return nil, err
		}
		switch k := key.(type) {
		case int64:
			if k != 0 { // job 0 is no job: the wire's empty key
				t.Key = strconv.FormatInt(k, 10)
			}
		case string:
			t.Key = k
		case []byte:
			t.Key = string(k)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FactorySpendSince is what one repo, person or team has spent on Factory
// calls from since: the figure a monthly cap is checked against.
func (st *Store) FactorySpendSince(since string, by FactoryGroup, key string) (float64, error) {
	col, ok := by.column()
	if !ok {
		return 0, fmt.Errorf("factory spend cannot be grouped by %q", by)
	}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	var usd float64
	err = db.QueryRow(`SELECT coalesce(sum(usd), 0) FROM factory_spend WHERE at >= ? AND `+col+` = ?`, since, key).Scan(&usd)
	return usd, err
}

// FactoryRunSpend separates provider bills from spending already on the
// job before those calls. Neither includes calls from before Bring back.
func (st *Store) FactoryRunSpend(job, run int) (billed, jobOnly float64, err error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, 0, err
	}
	err = db.QueryRow(`SELECT coalesce(sum(usd), 0), coalesce(max(job_only), 0) FROM factory_spend WHERE job = ? AND run = ?`, job, run).Scan(&billed, &jobOnly)
	return
}

// FactoryJobSpend is one job's whole Factory spend, whenever it was made.
func (st *Store) FactoryJobSpend(job int) (FactoryTotal, error) {
	t := FactoryTotal{Key: strconv.Itoa(job)}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return t, err
	}
	err = db.QueryRow(`SELECT coalesce(sum(usd), 0), coalesce(sum(quote_usd), 0), count(*), coalesce(sum(over_quote), 0)
		FROM factory_spend WHERE job = ?`, job).Scan(&t.USD, &t.QuoteUSD, &t.Calls, &t.OverQuote)
	return t, err
}

// FactoryRunSpends checks all the jobs sharing a service in one read.
func (st *Store) FactoryRunSpends(runs map[int]int) (map[int]float64, error) {
	out := make(map[int]float64, len(runs))
	if len(runs) == 0 {
		return out, nil
	}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	args := make([]any, 0, 2*len(runs))
	marks := make([]string, 0, len(runs))
	for job, run := range runs {
		args = append(args, job, run)
		marks = append(marks, "(?,?)")
	}
	rows, err := db.Query(`SELECT job, sum(usd) + max(job_only) FROM factory_spend WHERE (job, run) IN (VALUES `+strings.Join(marks, ",")+`) GROUP BY job`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var job int
		var usd float64
		if err := rows.Scan(&job, &usd); err != nil {
			return nil, err
		}
		out[job] = usd
	}
	return out, rows.Err()
}

// FactoryJobCalls is one job's calls, oldest first: the job's quote-vs-actual page.
func (st *Store) FactoryJobCalls(job int) ([]FactoryCall, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT at, job, run, job_only, step, repo, role, model, started_by, team, service, tokens_in, tokens_out,
		cached, quote_usd, usd, generation, key FROM factory_spend WHERE job = ? ORDER BY seq`, job)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FactoryCall
	for rows.Next() {
		var c FactoryCall
		if err := rows.Scan(&c.At, &c.Job, &c.Run, &c.JobOnly, &c.Step, &c.Repo, &c.Role, &c.Model, &c.StartedBy, &c.Team, &c.Service,
			&c.TokensIn, &c.TokensOut, &c.Cached, &c.QuoteUSD, &c.CostUSD, &c.GenerationID, &c.Key); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
