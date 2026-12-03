package store

import (
	"context"
	"sync"
)

// agentReady remembers which open stores already have the agent_pending
// table this area adds on top of schema.go.
var agentReady sync.Map // *Store → struct{}

// ensureAgent creates agent_pending once per store: a steer of an agent
// channel that loosens its job waits there for the person's yes or no.
func (s *Store) ensureAgent(ctx context.Context) error {
	if _, ok := agentReady.Load(s); ok {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS agent_pending (
  id            TEXT PRIMARY KEY,
  scope         TEXT NOT NULL,
  channel_id    TEXT NOT NULL,
  proposed_json TEXT NOT NULL,
  why           TEXT NOT NULL DEFAULT '',
  change        TEXT NOT NULL DEFAULT '',
  hash          TEXT NOT NULL DEFAULT '',
  base_rev      INTEGER NOT NULL DEFAULT 0,
  status        TEXT NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL,
  settled_at    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS agent_pending_channel ON agent_pending(scope, channel_id, hash)`)
	if err != nil {
		return err
	}
	agentReady.Store(s, struct{}{})
	return nil
}
