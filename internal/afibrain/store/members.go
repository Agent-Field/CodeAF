package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Member is the record of a thread (case) living in a channel (collection).
type Member struct {
	CollectionID string    `json:"collectionId"`
	TopicID      string    `json:"topicId"`
	Reason       string    `json:"reason"` // kind | watch | you
	AddedAt      time.Time `json:"addedAt"`
}

func validReason(r string) bool {
	return r == ab.MemberByKind || r == ab.MemberByWatch || r == ab.MemberByYou
}

// memberPair loads both ends inside scope: the collection must be a
// collection and the member a case.
func memberPair(ctx context.Context, q tpQuerier, scope ab.Scope, collectionID, topicID string) (ab.Topic, error) {
	col, err := tpLoad(ctx, q, scope, collectionID)
	if err != nil {
		return ab.Topic{}, err
	}
	if col.Class != ab.ClassCollection {
		return ab.Topic{}, fmt.Errorf("afibrain: %s is not a channel", collectionID)
	}
	t, err := tpLoad(ctx, q, scope, topicID)
	if err != nil {
		return ab.Topic{}, err
	}
	if t.Class != ab.ClassCase {
		return ab.Topic{}, errors.New("afibrain: only threads go in a channel")
	}
	return t, nil
}

// AddMember places a thread (case) in a channel (collection). A thread
// lives in at most one channel: topics.channel holds it, and topic_members
// keeps the record (reason, when, and removals by you).
//
// Your hand wins over rules: a rule (kind or watch) never moves a thread that
// already has a channel, and never puts back a thread you removed from that
// channel. You (reason you) can always place or move it. Placing a thread
// where it already is, is a no-op, except that you doing it makes it yours.
// A move bumps the thread's revision so an open screen sees it changed.
func (s *Store) AddMember(ctx context.Context, scope ab.Scope, collectionID, topicID, reason string) error {
	if !validReason(reason) {
		return fmt.Errorf("afibrain: unknown member reason %q", reason)
	}
	byYou := reason == ab.MemberByYou
	return s.write(ctx, func(tx *sql.Tx) error {
		t, err := memberPair(ctx, tx, scope, collectionID, topicID)
		if err != nil {
			return err
		}
		if t.Channel != "" && t.Channel != collectionID && !byYou {
			return nil
		}
		var removed int
		var cur string
		err = tx.QueryRowContext(ctx, `SELECT removed, reason FROM topic_members WHERE collection_id = ? AND topic_id = ?`, collectionID, topicID).Scan(&removed, &cur)
		now := s.tpNow(ctx)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `INSERT INTO topic_members(collection_id, topic_id, reason, added_at) VALUES (?,?,?,?)`, collectionID, topicID, reason, ms(now)); err != nil {
				return err
			}
		case err != nil:
			return err
		case removed != 0 && !byYou:
			return nil
		case byYou && (removed != 0 || cur != ab.MemberByYou):
			if _, err := tx.ExecContext(ctx, `UPDATE topic_members SET removed = 0, reason = ?, added_at = CASE WHEN removed = 0 THEN added_at ELSE ? END WHERE collection_id = ? AND topic_id = ?`, reason, ms(now), collectionID, topicID); err != nil {
				return err
			}
		}
		if t.Channel == collectionID {
			return nil
		}
		if t.Channel != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE topic_members SET removed = 1, reason = ? WHERE collection_id = ? AND topic_id = ?`, ab.MemberByYou, t.Channel, topicID); err != nil {
				return err
			}
		}
		return tpSetChannel(ctx, tx, t, collectionID, now)
	})
}

func tpSetChannel(ctx context.Context, q tpQuerier, t ab.Topic, channel string, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE topics SET channel = ?, rev = rev + 1, updated_at = ? WHERE id = ? AND scope = ? AND rev = ?`,
		channel, ms(now), t.ID, string(t.Scope), t.Rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrStale
	}
	return nil
}

// RemoveMember takes a thread out of a channel by your hand; it goes back to
// living only in the home chat. The record stays, marked removed, so no rule
// puts it back.
func (s *Store) RemoveMember(ctx context.Context, scope ab.Scope, collectionID, topicID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		t, err := memberPair(ctx, tx, scope, collectionID, topicID)
		if err != nil {
			return err
		}
		now := s.tpNow(ctx)
		if _, err := tx.ExecContext(ctx, `INSERT INTO topic_members(collection_id, topic_id, reason, added_at, removed) VALUES (?,?,?,?,1)
 ON CONFLICT(collection_id, topic_id) DO UPDATE SET removed = 1, reason = excluded.reason`,
			collectionID, topicID, ab.MemberByYou, ms(now)); err != nil {
			return err
		}
		if t.Channel != collectionID {
			return nil
		}
		return tpSetChannel(ctx, tx, t, "", now)
	})
}

// MembersOf lists a collection's current members, oldest first.
func (s *Store) MembersOf(ctx context.Context, scope ab.Scope, collectionID string) ([]Member, error) {
	if _, err := tpLoad(ctx, s.db, scope, collectionID); err != nil {
		return nil, err
	}
	return s.members(ctx, scope, `collection_id = ?`, collectionID)
}

// CollectionsOf lists the channel a thread currently lives in (at most one).
func (s *Store) CollectionsOf(ctx context.Context, scope ab.Scope, topicID string) ([]Member, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	return s.members(ctx, scope, `topic_id = ?`, topicID)
}

func (s *Store) members(ctx context.Context, scope ab.Scope, where, id string) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT collection_id, topic_id, reason, added_at FROM topic_members WHERE `+where+`
 AND collection_id`+tpInScope+` AND topic_id`+tpInScope+` AND removed = 0 ORDER BY added_at, rowid`, id, string(scope), string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		var at int64
		if err := rows.Scan(&m.CollectionID, &m.TopicID, &m.Reason, &at); err != nil {
			return nil, err
		}
		m.AddedAt = fromMS(at)
		out = append(out, m)
	}
	return out, rows.Err()
}
