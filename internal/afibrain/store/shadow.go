package store

import (
	"time"

	"context"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// RecordWouldPing records that a ping would have gone out on day (the
// person's local day, "2006-01-02") for a thread, at ctx's time (WithAt) or
// the store clock. Shadow mode calls it instead of notifying anyone.
func (s *Store) RecordWouldPing(ctx context.Context, scope ab.Scope, day, topicID string) error {
	if !scope.Valid() {
		return ab.ErrScopeWall
	}
	if err := s.ensureShadow(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO shadow_pings (scope, day, topic_id, at) VALUES (?, ?, ?, ?)`,
		string(scope), day, topicID, ms(s.tpNow(ctx)))
	return err
}

// WouldPingsOn counts the day's would-have-pinged rows in scope.
func (s *Store) WouldPingsOn(ctx context.Context, scope ab.Scope, day string) (int, error) {
	if !scope.Valid() {
		return 0, ab.ErrScopeWall
	}
	if err := s.ensureShadow(ctx); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shadow_pings WHERE scope = ? AND day = ?`, string(scope), day).Scan(&n)
	return n, err
}

// AtOf is the "as of" time WithAt put on ctx, if any.
func AtOf(ctx context.Context) (time.Time, bool) {
	at, ok := ctx.Value(tpAtKey{}).(time.Time)
	return at, ok
}
