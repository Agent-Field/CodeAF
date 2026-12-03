package store

import (
	"context"
	"sync"
)

// shadowReady remembers which open stores already have the shadow_pings
// table this area adds on top of schema.go.
var shadowReady sync.Map // *Store → struct{}

// ensureShadow creates shadow_pings once per store: in shadow mode, one row
// per ping that would have gone out (the day, the thread id and the time;
// never a lead-in or any other content).
func (s *Store) ensureShadow(ctx context.Context) error {
	if _, ok := shadowReady.Load(s); ok {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS shadow_pings (
  scope    TEXT NOT NULL,
  day      TEXT NOT NULL,
  topic_id TEXT NOT NULL,
  at       INTEGER NOT NULL
)`)
	if err != nil {
		return err
	}
	shadowReady.Store(s, struct{}{})
	return nil
}
