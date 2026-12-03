package store

// run.go holds the reads and marks the runner (internal/afibrain/run) needs
// on top of signals.go and topics.go: the untriaged queue, a thread's signal
// threads and actors, and the backfill progress rows.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// maxUntriaged bounds one read of the untriaged queue.
const maxUntriaged = 500

// UntriagedSignals lists the scope's signals from source that have no triage
// mark yet, oldest first: new ones, and ones an earlier step left for later
// (the budget was spent). since bounds how old a signal may be ("" source
// means every source; a zero since means no bound). limit caps the list; 0
// means maxUntriaged, a negative limit means no cap (a backfill window).
func (s *Store) UntriagedSignals(ctx context.Context, scope ab.Scope, source string, since time.Time, limit int) ([]ab.Signal, error) {
	if !scope.Valid() {
		return nil, ab.ErrScopeWall
	}
	switch {
	case limit == 0:
		limit = maxUntriaged
	case limit < 0:
		limit = -1 // SQLite: no limit
	}
	q := `SELECT ` + signalColumns + ` FROM signals WHERE scope = ? AND triage = '' AND occurred_at >= ?`
	args := []any{string(scope), ms(since)}
	if source = strings.TrimSpace(source); source != "" {
		q += ` AND source = ?`
		args = append(args, source)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY occurred_at, received_at, id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.Signal
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sig)
	}
	return out, rows.Err()
}

// MarkSignal records a non-model triage mark on a signal (a rules drop, a
// backfill skip), so it leaves the untriaged queue.
func (s *Store) MarkSignal(ctx context.Context, scope ab.Scope, id string, mark map[string]string) error {
	raw, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	return s.SetSignalTriage(ctx, scope, id, raw, "")
}

// ThreadSignals lists the thread keys and actors of the signals linked to a
// Topic, each once, in first-seen order.
func (s *Store) ThreadSignals(ctx context.Context, scope ab.Scope, topicID string) (threadKeys, actors []string, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT thread_key, actors FROM signals WHERE scope = ? AND topic_id = ? ORDER BY occurred_at, id`,
		string(scope), topicID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	seenK, seenA := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, nil, err
		}
		if key != "" && !seenK[key] {
			seenK[key] = true
			threadKeys = append(threadKeys, key)
		}
		var as []string
		if err := json.Unmarshal([]byte(raw), &as); err != nil {
			return nil, nil, err
		}
		for _, a := range as {
			if l := strings.ToLower(strings.TrimSpace(a)); l != "" && !seenA[l] {
				seenA[l] = true
				actors = append(actors, a)
			}
		}
	}
	return threadKeys, actors, rows.Err()
}

// BackfillRow is one first-connect backfill's progress.
type BackfillRow struct {
	Scope       ab.Scope
	Source      string
	StartedAt   time.Time
	FinishedAt  *time.Time
	DaysCovered int
	Signals     int
	SpendUSD    float64
}

// GetBackfill reads a source's backfill row in scope, or ErrNotFound.
func (s *Store) GetBackfill(ctx context.Context, scope ab.Scope, source string) (BackfillRow, error) {
	return scanBackfill(s.db.QueryRowContext(ctx, `SELECT scope, source, started_at, finished_at, days_covered, signals, spend_usd
 FROM backfills WHERE scope = ? AND source = ?`, string(scope), strings.TrimSpace(source)))
}

// LatestBackfill reads the scope's most recently started backfill, or ErrNotFound.
func (s *Store) LatestBackfill(ctx context.Context, scope ab.Scope) (BackfillRow, error) {
	return scanBackfill(s.db.QueryRowContext(ctx, `SELECT scope, source, started_at, finished_at, days_covered, signals, spend_usd
 FROM backfills WHERE scope = ? ORDER BY started_at DESC, rowid DESC LIMIT 1`, string(scope)))
}

// ClaimBackfill starts a source's backfill row unless one exists. It reports
// the existing row and claimed=false when it does (done, or another run or
// a crashed one started it), so two calls never both run from scratch.
func (s *Store) ClaimBackfill(ctx context.Context, scope ab.Scope, source string, at time.Time) (BackfillRow, bool, error) {
	source = strings.TrimSpace(source)
	if !scope.Valid() || source == "" {
		return BackfillRow{}, false, errors.New("afibrain: a backfill needs a scope and a source")
	}
	var claimed bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO backfills(scope, source, started_at) VALUES (?,?,?) ON CONFLICT(scope, source) DO NOTHING`,
			string(scope), source, ms(at))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n == 1
		return err
	})
	if err != nil {
		return BackfillRow{}, false, err
	}
	row, err := s.GetBackfill(ctx, scope, source)
	return row, claimed, err
}

// PutBackfill writes a backfill's progress (insert or replace).
func (s *Store) PutBackfill(ctx context.Context, b BackfillRow) error {
	if !b.Scope.Valid() || strings.TrimSpace(b.Source) == "" {
		return errors.New("afibrain: a backfill needs a scope and a source")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO backfills(scope, source, started_at, finished_at, days_covered, signals, spend_usd)
 VALUES (?,?,?,?,?,?,?) ON CONFLICT(scope, source) DO UPDATE SET started_at = excluded.started_at,
 finished_at = excluded.finished_at, days_covered = excluded.days_covered, signals = excluded.signals, spend_usd = excluded.spend_usd`,
			string(b.Scope), strings.TrimSpace(b.Source), ms(b.StartedAt), msp(b.FinishedAt), b.DaysCovered, b.Signals, b.SpendUSD)
		return err
	})
}

func scanBackfill(r rowScanner) (BackfillRow, error) {
	var b BackfillRow
	var scope string
	var started, finished int64
	err := r.Scan(&scope, &b.Source, &started, &finished, &b.DaysCovered, &b.Signals, &b.SpendUSD)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, err
	}
	b.Scope, b.StartedAt, b.FinishedAt = ab.Scope(scope), fromMS(started), fromMSP(finished)
	return b, nil
}
