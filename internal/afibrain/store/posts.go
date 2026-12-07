package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// maxPosts caps one Posts page.
const maxPosts = 500

// AppendPost adds one entry to a Topic's stream (the channel page) and
// returns it with its sequence number. The stream is append-only, so a post
// takes no revision; it makes the Topic unread until MarkSeen passes it.
func (s *Store) AppendPost(ctx context.Context, scope ab.Scope, p ab.Post) (ab.Post, error) {
	if p.Author != ab.AuthorAfi && p.Author != ab.AuthorMe {
		return ab.Post{}, fmt.Errorf("afibrain: unknown post author %q", p.Author)
	}
	if p.Kind == "" {
		return ab.Post{}, errors.New("afibrain: a post needs a kind")
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tpLoad(ctx, tx, scope, p.TopicID); err != nil {
			return err
		}
		p.At = s.tpNow(ctx)
		res, err := tx.ExecContext(ctx, `INSERT INTO topic_posts(topic_id, at, author, kind, item) VALUES (?,?,?,?,?)`,
			p.TopicID, ms(p.At), p.Author, p.Kind, tpJSON(p.Item))
		if err != nil {
			return err
		}
		p.Seq, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return ab.Post{}, err
	}
	return p, nil
}

// Posts lists a Topic's posts after afterSeq, oldest first, at most limit.
func (s *Store) Posts(ctx context.Context, scope ab.Scope, topicID string, afterSeq int64, limit int) ([]ab.Post, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxPosts {
		limit = maxPosts
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq, topic_id, at, author, kind, item FROM topic_posts WHERE topic_id = ? AND topic_id`+tpInScope+` AND seq > ? ORDER BY seq LIMIT ?`, topicID, string(scope), afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.Post
	for rows.Next() {
		var p ab.Post
		var at int64
		var item string
		if err := rows.Scan(&p.Seq, &p.TopicID, &at, &p.Author, &p.Kind, &item); err != nil {
			return nil, err
		}
		p.At = fromMS(at)
		if err := tpUnjson(item, &p.Item); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkSeen records that the person has seen the Topic's posts up to seq. It
// only moves forward and never past the last post, so it is safe to call out
// of order and needs no revision.
func (s *Store) MarkSeen(ctx context.Context, scope ab.Scope, topicID string, seq int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tpLoad(ctx, tx, scope, topicID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE topics SET seen_seq = MAX(seen_seq,
 MIN(?, (SELECT COALESCE(MAX(seq), 0) FROM topic_posts WHERE topic_id = ?))) WHERE id = ? AND scope = ?`,
			seq, topicID, topicID, string(scope))
		return err
	})
}

// SetMuted hides (or shows) the Topic's badge; a muted Topic never pings.
func (s *Store) SetMuted(ctx context.Context, scope ab.Scope, topicID string, expectedRev int64, muted bool) (ab.Topic, error) {
	return s.UpdateTopic(ctx, scope, topicID, expectedRev, func(t *ab.Topic) error {
		t.Muted = muted
		return nil
	})
}

// SetPinned keeps (or stops keeping) a Topic: a pinned Topic never archives,
// and pinning an archived one brings it back. Collections stay pinned.
func (s *Store) SetPinned(ctx context.Context, scope ab.Scope, topicID string, expectedRev int64, pinned bool) (ab.Topic, error) {
	return s.UpdateTopic(ctx, scope, topicID, expectedRev, func(t *ab.Topic) error {
		if t.Class == ab.ClassCollection && !pinned {
			return errors.New("afibrain: a collection is always pinned")
		}
		t.Pinned = pinned
		return nil
	})
}
