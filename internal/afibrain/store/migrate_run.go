package store

import (
	"context"
	"sync"
)

// runReady remembers which open stores already have the
// channel_proposals table this area adds on top of schema.go.
var runReady sync.Map // *Store → struct{}

// ensureRun creates channel_proposals once per store: every channel
// Afi proposed, one row per (scope, name), so a name is proposed only once.
func (s *Store) ensureRun(ctx context.Context) error {
	if _, ok := runReady.Load(s); ok {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS channel_proposals (
  scope       TEXT NOT NULL,
  name        TEXT NOT NULL,
  ask_id      TEXT NOT NULL DEFAULT '',
  anchor_id   TEXT NOT NULL DEFAULT '',
  thread_ids  TEXT NOT NULL DEFAULT '[]',
  status      TEXT NOT NULL,
  proposed_at INTEGER NOT NULL,
  settled_at  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, name)
)`)
	if err != nil {
		return err
	}
	runReady.Store(s, struct{}{})
	return nil
}
