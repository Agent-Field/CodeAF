package store

import (
	"context"
	"sync"
)

// messagesReady remembers which open stores already have the message
// area's tables, which this area adds on top of schema.go.
var messagesReady sync.Map // *Store → struct{}

// messagesDDL is the message area: replies, threads, reactions and quotes
// on Afi's conversations (afi.messages).
//
//   - afi_messages: every message the engine holds. A home conversation's
//     top-level messages are the desk's, so only what hangs off them lives
//     here; a channel's top-level messages live here too. parent_id is set on
//     a thread reply. A deleted message keeps its row, emptied, with deleted_at set.
//   - afi_reactions: one row per (message, emoji, person); at orders groups
//     and people by first reaction.
//   - afi_quotes: the quote a desk-held home message carried.
//   - afi_reaction_meanings: what a reaction on an Afi message teaches; seeded
//     per scope, the person's edits win.
//   - afi_message_acts: the typed user acts on messages (react), kept even
//     when they teach nothing.
var messagesDDL = []string{
	`CREATE TABLE IF NOT EXISTS afi_messages (
  id         TEXT PRIMARY KEY,
  scope      TEXT NOT NULL,
  conv       TEXT NOT NULL,
  parent_id  TEXT NOT NULL DEFAULT '',
  author     TEXT NOT NULL,
  text       TEXT NOT NULL DEFAULT '',
  quote      TEXT NOT NULL DEFAULT '',
  also_sent  INTEGER NOT NULL DEFAULT 0,
  at         INTEGER NOT NULL,
  edited_at  INTEGER NOT NULL DEFAULT 0,
  deleted_at INTEGER NOT NULL DEFAULT 0
)`,
	`CREATE INDEX IF NOT EXISTS afi_messages_conv ON afi_messages(scope, conv, parent_id, at)`,
	`CREATE TABLE IF NOT EXISTS afi_reactions (
  scope      TEXT NOT NULL,
  conv       TEXT NOT NULL,
  message_id TEXT NOT NULL,
  emoji      TEXT NOT NULL,
  who        TEXT NOT NULL,
  at         INTEGER NOT NULL,
  PRIMARY KEY (scope, conv, message_id, emoji, who)
)`,
	`CREATE TABLE IF NOT EXISTS afi_quotes (
  scope      TEXT NOT NULL,
  conv       TEXT NOT NULL,
  message_id TEXT NOT NULL,
  quote      TEXT NOT NULL,
  PRIMARY KEY (scope, conv, message_id)
)`,
	`CREATE TABLE IF NOT EXISTS afi_reaction_meanings (
  scope   TEXT NOT NULL,
  emoji   TEXT NOT NULL,
  meaning TEXT NOT NULL,
  PRIMARY KEY (scope, emoji)
)`,
	`CREATE TABLE IF NOT EXISTS afi_message_acts (
  id         TEXT PRIMARY KEY,
  scope      TEXT NOT NULL,
  kind       TEXT NOT NULL,
  conv       TEXT NOT NULL,
  message_id TEXT NOT NULL,
  emoji      TEXT NOT NULL DEFAULT '',
  meaning    TEXT NOT NULL DEFAULT '',
  at         INTEGER NOT NULL
)`,
}

// ensureMessages creates the message area's tables once per store.
func (s *Store) ensureMessages(ctx context.Context) error {
	if _, ok := messagesReady.Load(s); ok {
		return nil
	}
	for _, ddl := range messagesDDL {
		if _, err := s.db.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	messagesReady.Store(s, struct{}{})
	return nil
}
