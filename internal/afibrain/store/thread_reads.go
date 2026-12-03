package store

// thread_reads.go holds the small reads and the one channel act the brain
// facade needs on top of topics.go: post counts (a row's replies), the
// actors behind a thread (for a learned move) and archiving a channel.

import (
	"context"
	"database/sql"
	"encoding/json"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// PostCounts is the number of posts per Topic in scope.
func (s *Store) PostCounts(ctx context.Context, scope ab.Scope) (map[string]int, error) {
	out := map[string]int{}
	if !scope.Valid() {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT topic_id, COUNT(*) FROM topic_posts WHERE topic_id`+tpInScope+` GROUP BY topic_id`, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ThreadActors lists the distinct actors of the signals linked to a thread,
// in the order Afi first saw them.
func (s *Store) ThreadActors(ctx context.Context, scope ab.Scope, topicID string) ([]string, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT actors FROM signals WHERE scope = ? AND topic_id = ? ORDER BY occurred_at, rowid`, string(scope), topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var actors []string
		if err := json.Unmarshal([]byte(raw), &actors); err != nil {
			continue
		}
		for _, a := range actors {
			if a != "" && !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out, rows.Err()
}

// ArchiveChannel moves a channel (collection) to "Archived" under its
// expected revision. Its threads keep their channel. A Topic that is not a
// channel reads as ErrNotFound.
func (s *Store) ArchiveChannel(ctx context.Context, scope ab.Scope, id string, expectedRev int64) (ab.Topic, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		t, err := tpLoad(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if t.Class != ab.ClassCollection {
			return ErrNotFound
		}
		if t.Rev != expectedRev {
			return ErrStale
		}
		if t.ArchivedAt != nil {
			return nil
		}
		now := s.tpNow(ctx)
		res, err := tx.ExecContext(ctx, `UPDATE topics SET archived_at = ?, updated_at = ?, rev = rev + 1 WHERE id = ? AND scope = ? AND rev = ?`,
			ms(now), ms(now), id, string(scope), expectedRev)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrStale
		}
		return tpEvent(ctx, tx, id, now, ab.TopicEvent{Kind: ab.EventState, Note: "archived"})
	})
	if err != nil {
		return ab.Topic{}, err
	}
	return s.GetTopic(ctx, scope, id)
}
