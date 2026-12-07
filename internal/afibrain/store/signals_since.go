package store

import (
	"context"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// maxSignalsSince bounds one SignalsSince read.
const maxSignalsSince = 200

// SignalsSince reads the signals already ingested in scope from the named
// sources after since (by when they were received), oldest first, at most
// limit. It reads only what the brain holds; it never reaches a source.
func (s *Store) SignalsSince(ctx context.Context, scope ab.Scope, sources []string, since time.Time, limit int) ([]ab.Signal, error) {
	if !scope.Valid() {
		return nil, ab.ErrScopeWall
	}
	if limit <= 0 || limit > maxSignalsSince {
		limit = maxSignalsSince
	}
	var names []string
	args := []any{string(scope), ms(since)}
	for _, src := range sources {
		if src = strings.TrimSpace(src); src != "" {
			names = append(names, "?")
			args = append(args, src)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+signalColumns+` FROM signals
  WHERE scope = ? AND received_at > ? AND source IN (`+strings.Join(names, ",")+`)
  ORDER BY received_at, id LIMIT ?`, args...)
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
