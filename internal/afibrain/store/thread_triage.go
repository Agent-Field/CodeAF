package store

import (
	"context"
	"encoding/json"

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
