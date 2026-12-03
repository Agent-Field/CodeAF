package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Member is one case Topic inside a collection (many-to-many).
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
func memberPair(ctx context.Context, q tpQuerier, scope ab.Scope, collectionID, topicID string) error {
	col, err := tpLoad(ctx, q, scope, collectionID)
	if err != nil {
		return err
	}
	if col.Class != ab.ClassCollection {
		return fmt.Errorf("afibrain: %s is not a collection", collectionID)
	}
	t, err := tpLoad(ctx, q, scope, topicID)
	if err != nil {
		return err
	}
	if t.Class != ab.ClassCase {
		return errors.New("afibrain: only cases join a collection")
	}
	return nil
}

// AddMember puts a case into a collection. Your hand wins over rules: once
// you removed a case, a rule (kind or watch) never adds it back; only you
// can (reason you). Adding an existing member is a no-op, except that you
// adding it makes it yours.
func (s *Store) AddMember(ctx context.Context, scope ab.Scope, collectionID, topicID, reason string) error {
	if !validReason(reason) {
		return fmt.Errorf("afibrain: unknown member reason %q", reason)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := memberPair(ctx, tx, scope, collectionID, topicID); err != nil {
			return err
		}
		var removed int
		var cur string
		err := tx.QueryRowContext(ctx, `SELECT removed, reason FROM topic_members WHERE collection_id = ? AND topic_id = ?`, collectionID, topicID).Scan(&removed, &cur)
		now := ms(s.tpNow(ctx))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(ctx, `INSERT INTO topic_members(collection_id, topic_id, reason, added_at) VALUES (?,?,?,?)`, collectionID, topicID, reason, now)
			return err
		case err != nil:
			return err
		case reason == ab.MemberByYou && (removed != 0 || cur != ab.MemberByYou):
			_, err = tx.ExecContext(ctx, `UPDATE topic_members SET removed = 0, reason = ?, added_at = CASE WHEN removed = 0 THEN added_at ELSE ? END WHERE collection_id = ? AND topic_id = ?`, reason, now, collectionID, topicID)
			return err
		}
		return nil
	})
}

// RemoveMember takes a case out of a collection by your hand. The row stays,
// marked removed, so no rule re-adds it.
func (s *Store) RemoveMember(ctx context.Context, scope ab.Scope, collectionID, topicID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := memberPair(ctx, tx, scope, collectionID, topicID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO topic_members(collection_id, topic_id, reason, added_at, removed) VALUES (?,?,?,?,1)
 ON CONFLICT(collection_id, topic_id) DO UPDATE SET removed = 1, reason = excluded.reason`,
			collectionID, topicID, ab.MemberByYou, ms(s.tpNow(ctx)))
		return err
	})
}

// MembersOf lists a collection's current members, oldest first.
func (s *Store) MembersOf(ctx context.Context, scope ab.Scope, collectionID string) ([]Member, error) {
	if _, err := tpLoad(ctx, s.db, scope, collectionID); err != nil {
		return nil, err
	}
	return s.members(ctx, `collection_id = ?`, collectionID)
}

// CollectionsOf lists the collections a case currently belongs to.
func (s *Store) CollectionsOf(ctx context.Context, scope ab.Scope, topicID string) ([]Member, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	return s.members(ctx, `topic_id = ?`, topicID)
}

func (s *Store) members(ctx context.Context, where, id string) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT collection_id, topic_id, reason, added_at FROM topic_members WHERE `+where+` AND removed = 0 ORDER BY added_at, rowid`, id)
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
