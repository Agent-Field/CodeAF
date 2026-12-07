package store

import (
	"context"
	"strconv"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// NewerVersion returns the latest stored version of sig's source event (the
// same source and external id, in sig's scope) when it is later than sig's
// own version: sig arrived out of order and is stale. It is ErrNotFound when
// sig is the newest version Afi holds, or carries no version.
func (s *Store) NewerVersion(ctx context.Context, scope ab.Scope, sig ab.Signal) (ab.Signal, error) {
	if !scope.Valid() || strings.TrimSpace(sig.Version) == "" {
		return ab.Signal{}, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+signalColumns+` FROM signals WHERE scope = ? AND source = ? AND external_id = ?`,
		string(scope), strings.TrimSpace(sig.Source), strings.TrimSpace(sig.ExternalID))
	if err != nil {
		return ab.Signal{}, err
	}
	defer rows.Close()
	var best ab.Signal
	found := false
	for rows.Next() {
		got, err := scanSignal(rows)
		if err != nil {
			return ab.Signal{}, err
		}
		if versionAfter(got.Version, sig.Version) && (!found || versionAfter(got.Version, best.Version)) {
			best, found = got, true
		}
	}
	if err := rows.Err(); err != nil {
		return ab.Signal{}, err
	}
	if !found {
		return ab.Signal{}, ErrNotFound
	}
	return best, nil
}

// versionAfter reports whether version a is later than b: numerically when
// both are integers (calendar sequence numbers), else by string order.
func versionAfter(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" || a == b {
		return false
	}
	na, errA := strconv.ParseInt(a, 10, 64)
	nb, errB := strconv.ParseInt(b, 10, 64)
	if errA == nil && errB == nil {
		return na > nb
	}
	return a > b
}
