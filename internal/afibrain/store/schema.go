package store

import (
	"context"
	"database/sql"
	"fmt"
)

// applicationID marks the file as Afi's brain ("AFIB").
const applicationID = 0x41464942

// schemaVersion bumps when a migration is added below.
const schemaVersion = 1

// schema is every table. Times are unix milliseconds; JSON columns hold the
// small nested shapes. Each area's file owns its queries, this file owns DDL.
const schema = `
CREATE TABLE IF NOT EXISTS signals (
  id          TEXT PRIMARY KEY,
  idem_key    TEXT NOT NULL UNIQUE,
  source      TEXT NOT NULL,
  external_id TEXT NOT NULL,
  version     TEXT NOT NULL DEFAULT '',
  scope       TEXT NOT NULL,
  owner       TEXT NOT NULL DEFAULT '',
  occurred_at INTEGER NOT NULL,
  received_at INTEGER NOT NULL,
  thread_key  TEXT NOT NULL DEFAULT '',
  subject     TEXT NOT NULL DEFAULT '',
  body        TEXT NOT NULL DEFAULT '',
  actors      TEXT NOT NULL DEFAULT '[]',
  links       TEXT NOT NULL DEFAULT '[]',
  headers     TEXT NOT NULL DEFAULT '{}',
  triage      TEXT NOT NULL DEFAULT '',
  topic_id    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS signals_scope_time ON signals(scope, occurred_at);
CREATE INDEX IF NOT EXISTS signals_thread ON signals(scope, thread_key);

CREATE TABLE IF NOT EXISTS cursors (
  source     TEXT NOT NULL,
  scope      TEXT NOT NULL,
  cursor     TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (source, scope)
);

CREATE TABLE IF NOT EXISTS topics (
  id          TEXT PRIMARY KEY,
  scope       TEXT NOT NULL,
  owner       TEXT NOT NULL DEFAULT '',
  kind        TEXT NOT NULL,
  class       TEXT NOT NULL DEFAULT 'case',
  key         TEXT NOT NULL,
  title       TEXT NOT NULL,
  state       TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT '[]',
  next        TEXT NOT NULL DEFAULT '{}',
  deadline_at INTEGER NOT NULL DEFAULT 0,
  expires_at  INTEGER NOT NULL DEFAULT 0,
  importance  INTEGER NOT NULL DEFAULT 1,
  sources     TEXT NOT NULL DEFAULT '[]',
  results     TEXT NOT NULL DEFAULT '[]',
  follows     TEXT NOT NULL DEFAULT '',
  pinned      INTEGER NOT NULL DEFAULT 0,
  rule        TEXT NOT NULL DEFAULT '',
  closed_at   INTEGER NOT NULL DEFAULT 0,
  archived_at INTEGER NOT NULL DEFAULT 0,
  chat_id     TEXT NOT NULL DEFAULT '',
  started_from TEXT NOT NULL DEFAULT '',
  channel     TEXT NOT NULL DEFAULT '',
  name        TEXT NOT NULL DEFAULT '',
  origin      TEXT NOT NULL DEFAULT '',
  seen_seq    INTEGER NOT NULL DEFAULT 0,
  muted       INTEGER NOT NULL DEFAULT 0,
  shown_rev   INTEGER NOT NULL DEFAULT 0,
  fact_rev    INTEGER NOT NULL DEFAULT 0,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  rev         INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS topics_scope_state ON topics(scope, state, archived_at);
CREATE INDEX IF NOT EXISTS topics_channel ON topics(scope, channel);
-- Channel names (collections) are unique per scope.
CREATE UNIQUE INDEX IF NOT EXISTS topics_channel_name ON topics(scope, name) WHERE class = 'collection' AND name <> '';
-- One OPEN case per (scope, key); a terminal topic's key may be reused by a
-- new topic that "follows" it.
CREATE UNIQUE INDEX IF NOT EXISTS topics_open_key ON topics(scope, key)
  WHERE state IN ('active','waiting_you','waiting_others','scheduled');

CREATE TABLE IF NOT EXISTS topic_members (
  collection_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  topic_id      TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  reason        TEXT NOT NULL,
  added_at      INTEGER NOT NULL,
  removed       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (collection_id, topic_id)
);

CREATE TABLE IF NOT EXISTS topic_events (
  seq      INTEGER PRIMARY KEY AUTOINCREMENT,
  topic_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  at       INTEGER NOT NULL,
  kind     TEXT NOT NULL,
  slot     TEXT NOT NULL DEFAULT '',
  from_v   TEXT NOT NULL DEFAULT '',
  to_v     TEXT NOT NULL DEFAULT '',
  signal   TEXT NOT NULL DEFAULT '',
  note     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS topic_events_topic ON topic_events(topic_id, seq);

CREATE TABLE IF NOT EXISTS topic_posts (
  seq      INTEGER PRIMARY KEY AUTOINCREMENT,
  topic_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  at       INTEGER NOT NULL,
  author   TEXT NOT NULL,
  kind     TEXT NOT NULL,
  item     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS topic_posts_topic ON topic_posts(topic_id, seq);

CREATE TABLE IF NOT EXISTS home_chats (
  id         TEXT PRIMARY KEY,
  scope      TEXT NOT NULL,
  owner      TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE (scope, owner)
);

CREATE TABLE IF NOT EXISTS home_items (
  seq             INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_id         TEXT NOT NULL REFERENCES home_chats(id) ON DELETE CASCADE,
  at              INTEGER NOT NULL,
  type            TEXT NOT NULL,
  author          TEXT NOT NULL DEFAULT '',
  text            TEXT NOT NULL DEFAULT '',
  lead_in         TEXT NOT NULL DEFAULT '',
  topic_id        TEXT NOT NULL DEFAULT '',
  quoted_topic_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS home_items_chat ON home_items(chat_id, seq);

CREATE TABLE IF NOT EXISTS live_cards (
  chat_id  TEXT NOT NULL REFERENCES home_chats(id) ON DELETE CASCADE,
  topic_id TEXT NOT NULL,
  item_seq INTEGER NOT NULL,
  discussed INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (chat_id, topic_id)
);

CREATE TABLE IF NOT EXISTS backfills (
  scope       TEXT NOT NULL,
  source      TEXT NOT NULL,
  started_at  INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  days_covered INTEGER NOT NULL DEFAULT 0,
  signals     INTEGER NOT NULL DEFAULT 0,
  spend_usd   REAL NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, source)
);

CREATE TABLE IF NOT EXISTS asks (
  id            TEXT PRIMARY KEY,
  topic_id      TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  scope         TEXT NOT NULL,
  kind          TEXT NOT NULL,
  question      TEXT NOT NULL,
  options       TEXT NOT NULL DEFAULT '[]',
  recommended   TEXT NOT NULL DEFAULT '',
  action_type   TEXT NOT NULL DEFAULT '',
  deadline_at   INTEGER NOT NULL DEFAULT 0,
  opened_at     INTEGER NOT NULL,
  shown_count   INTEGER NOT NULL DEFAULT 0,
  last_shown_at INTEGER NOT NULL DEFAULT 0,
  resurfaced_at INTEGER NOT NULL DEFAULT 0,
  answered_at   INTEGER NOT NULL DEFAULT 0,
  answer        TEXT NOT NULL DEFAULT '',
  closed_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS asks_topic ON asks(topic_id);

CREATE TABLE IF NOT EXISTS facts (
  id             TEXT PRIMARY KEY,
  scope          TEXT NOT NULL,
  topic_id       TEXT NOT NULL DEFAULT '',
  slot           TEXT NOT NULL DEFAULT '',
  subject        TEXT NOT NULL DEFAULT '',
  predicate      TEXT NOT NULL DEFAULT '',
  value          TEXT NOT NULL,
  valid_from     INTEGER NOT NULL DEFAULT 0,
  valid_to       INTEGER NOT NULL DEFAULT 0,
  recorded_at    INTEGER NOT NULL,
  invalid_at     INTEGER NOT NULL DEFAULT 0,
  superseded_by  TEXT NOT NULL DEFAULT '',
  confidence     REAL NOT NULL DEFAULT 1,
  importance     INTEGER NOT NULL DEFAULT 1,
  source_signal  TEXT NOT NULL DEFAULT '',
  origin         TEXT NOT NULL,
  migrated_from  TEXT NOT NULL DEFAULT '',
  last_access_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS facts_topic_slot ON facts(topic_id, slot, invalid_at);
CREATE INDEX IF NOT EXISTS facts_subject ON facts(scope, subject, predicate, invalid_at);
CREATE UNIQUE INDEX IF NOT EXISTS facts_migrated ON facts(migrated_from) WHERE migrated_from <> '';

CREATE TABLE IF NOT EXISTS commitments (
  id            TEXT PRIMARY KEY,
  scope         TEXT NOT NULL,
  by_ref        TEXT NOT NULL,
  to_ref        TEXT NOT NULL,
  what          TEXT NOT NULL,
  due_at        INTEGER NOT NULL DEFAULT 0,
  status        TEXT NOT NULL DEFAULT 'open',
  source_signal TEXT NOT NULL DEFAULT '',
  topic_id      TEXT NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  rev           INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS commitments_due ON commitments(scope, status, due_at);

CREATE TABLE IF NOT EXISTS policies (
  id          TEXT PRIMARY KEY,
  scope       TEXT NOT NULL,
  action_type TEXT NOT NULL,
  match       TEXT NOT NULL DEFAULT '{}',
  effect      TEXT NOT NULL,
  weight      REAL NOT NULL DEFAULT 1,
  origin      TEXT NOT NULL,
  count       INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS policies_action ON policies(scope, action_type);

CREATE TABLE IF NOT EXISTS trust (
  scope       TEXT NOT NULL,
  action_type TEXT NOT NULL,
  level       TEXT NOT NULL,
  approved    INTEGER NOT NULL DEFAULT 0,
  updated_at  INTEGER NOT NULL,
  PRIMARY KEY (scope, action_type)
);

CREATE TABLE IF NOT EXISTS suppressions (
  hash       TEXT PRIMARY KEY,
  scope      TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS budget (
  day        TEXT NOT NULL,
  scope      TEXT NOT NULL,
  pings      INTEGER NOT NULL DEFAULT 0,
  spend_usd  REAL NOT NULL DEFAULT 0,
  PRIMARY KEY (day, scope)
);
`

// ensureSchema makes the file Afi's brain, or checks that it is.
//
// A FRESH FILE IS MADE IN ONE COMMIT. The schema is thirty-odd statements and
// the file's two header numbers are two more, and run one by one each was its
// own transaction with its own disk flush (synchronous(FULL)): the desktop
// engine waits for this store before it says hello, so a first start spent
// most of its time flushing a file nobody had read yet. One transaction makes
// the same tables, indexes and header, and either all of them or none.
//
// A FILE THAT ALREADY CARRIES BOTH NUMBERS DOES NOT HAVE THEM WRITTEN AGAIN.
// Its header already says what these two numbers would say, and writing them
// again was two more flushes on every start. The schema still runs on every
// open, statement by statement as before, because every one of its statements
// is IF NOT EXISTS and that is how a table a build adds reaches a file made by
// an older one without a version bump.
func (s *Store) ensureSchema(ctx context.Context) error {
	app, version, err := s.header(ctx, s.db)
	if err != nil {
		return err
	}
	if app == applicationID && version == schemaVersion {
		if _, err := s.db.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("afibrain: schema: %w", err)
		}
		return nil
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		// READ AGAIN UNDER THE WRITE LOCK: another process opening the same
		// file may have finished it between the reads above and this lock, and
		// then there is nothing left to write but the schema's own no-ops.
		app, version, err := s.header(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("afibrain: schema: %w", err)
		}
		if app != applicationID {
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA application_id = %d`, applicationID)); err != nil {
				return err
			}
		}
		if version != schemaVersion {
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
				return err
			}
		}
		return nil
	})
}

// header reads the file's two numbers, and refuses a file that is another
// application's.
func (s *Store) header(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (app, version int64, err error) {
	if err := q.QueryRowContext(ctx, `PRAGMA application_id`).Scan(&app); err != nil {
		return 0, 0, fmt.Errorf("afibrain: %w", err)
	}
	if app != 0 && app != applicationID {
		return 0, 0, fmt.Errorf("afibrain: %s is not Afi's brain", DatabaseName)
	}
	if err := q.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return 0, 0, fmt.Errorf("afibrain: %w", err)
	}
	return app, version, nil
}
