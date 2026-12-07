package store

import (
	"context"
	"strings"
	"sync"
)

// asksReady remembers which open stores already have the Ask columns this
// area adds on top of schema.go.
var asksReady sync.Map // *Store → struct{}

// ensureAsks adds asks.aged_at (when an unanswered Ask moved to "Still
// open") and asks.closes_on (the answers that finish its case), once per
// store. Older brain files get it on first use.
func (s *Store) ensureAsks(ctx context.Context) error {
	if _, ok := asksReady.Load(s); ok {
		return nil
	}
	for _, col := range []string{
		`aged_at INTEGER NOT NULL DEFAULT 0`,
		`closes_on TEXT NOT NULL DEFAULT ''`, // the options that finish the case, JSON
	} {
		_, err := s.db.ExecContext(ctx, `ALTER TABLE asks ADD COLUMN `+col)
		if err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	asksReady.Store(s, struct{}{})
	return nil
}
