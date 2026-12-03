package store

// budget.go is the attention and spend budget per (day, scope): model spend
// is reserved before a call runs and settled at its actual cost, and pings
// are taken one at a time under a daily maximum. day is the person's local
// date ("2006-01-02"); the caller picks the zone.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// ErrBudgetSpent refuses a reservation the day's cap cannot cover.
var ErrBudgetSpent = errors.New("afibrain: the day's model budget is spent")

func budgetRow(ctx context.Context, tx *sql.Tx, scope ab.Scope, day string) error {
	if !scope.Valid() || day == "" {
		return ab.ErrScopeWall
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO budget(day, scope) VALUES (?,?) ON CONFLICT(day, scope) DO NOTHING`, day, string(scope))
	return err
}

// ReserveSpend holds usd against the day's cap, or refuses with
// ErrBudgetSpent when spend so far plus usd would pass it.
func (s *Store) ReserveSpend(ctx context.Context, scope ab.Scope, day string, usd, capUSD float64) error {
	if usd < 0 {
		return fmt.Errorf("afibrain: a negative reservation %v", usd)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := budgetRow(ctx, tx, scope, day); err != nil {
			return err
		}
		var spent float64
		if err := tx.QueryRowContext(ctx, `SELECT spend_usd FROM budget WHERE day = ? AND scope = ?`, day, string(scope)).Scan(&spent); err != nil {
			return err
		}
		if spent+usd > capUSD+1e-12 {
			return ErrBudgetSpent
		}
		_, err := tx.ExecContext(ctx, `UPDATE budget SET spend_usd = spend_usd + ? WHERE day = ? AND scope = ?`, usd, day, string(scope))
		return err
	})
}

// SettleSpend moves the day's spend by delta (actual minus reserved). Spend
// never goes below zero.
func (s *Store) SettleSpend(ctx context.Context, scope ab.Scope, day string, delta float64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := budgetRow(ctx, tx, scope, day); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE budget SET spend_usd = MAX(0, spend_usd + ?) WHERE day = ? AND scope = ?`, delta, day, string(scope))
		return err
	})
}

// SpendOn is the day's model spend in scope.
func (s *Store) SpendOn(ctx context.Context, scope ab.Scope, day string) (float64, error) {
	if !scope.Valid() {
		return 0, ab.ErrScopeWall
	}
	var v float64
	err := s.db.QueryRowContext(ctx, `SELECT spend_usd FROM budget WHERE day = ? AND scope = ?`, day, string(scope)).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

// TakePing counts one ping for the day unless max are already taken; it
// reports whether the ping may go.
func (s *Store) TakePing(ctx context.Context, scope ab.Scope, day string, max int) (bool, error) {
	var ok bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := budgetRow(ctx, tx, scope, day); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE budget SET pings = pings + 1 WHERE day = ? AND scope = ? AND pings < ?`, day, string(scope), max)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		ok = n == 1
		return err
	})
	return ok, err
}

// PingsOn is how many pings the day has taken in scope.
func (s *Store) PingsOn(ctx context.Context, scope ab.Scope, day string) (int, error) {
	if !scope.Valid() {
		return 0, ab.ErrScopeWall
	}
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT pings FROM budget WHERE day = ? AND scope = ?`, day, string(scope)).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return v, err
}
