package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// ThreadTriages returns the recorded triage of every signal that landed on
// the thread, oldest first (empty entries skipped). Another scope's thread
// has none.
func (s *Store) ThreadTriages(ctx context.Context, scope ab.Scope, topicID string) ([]json.RawMessage, error) {
	if !scope.Valid() {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT triage FROM signals WHERE scope = ? AND topic_id = ? AND triage != '' ORDER BY occurred_at, id`,
		string(scope), topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(raw))
	}
	return out, rows.Err()
}

// LatestThreadTriage returns the recorded triage of the latest signal that
// landed on the thread (ThreadTriages' order) and when that signal was
// received. ok is false when no signal on the thread carries a triage;
// another scope's thread has none.
func (s *Store) LatestThreadTriage(ctx context.Context, scope ab.Scope, topicID string) (raw json.RawMessage, received time.Time, ok bool, err error) {
	if !scope.Valid() {
		return nil, time.Time{}, false, nil
	}
	var triage string
	var at int64
	err = s.db.QueryRowContext(ctx, `SELECT triage, received_at FROM signals WHERE scope = ? AND topic_id = ? AND triage != '' ORDER BY occurred_at DESC, id DESC LIMIT 1`,
		string(scope), topicID).Scan(&triage, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return json.RawMessage(triage), fromMS(at), true, nil
}
