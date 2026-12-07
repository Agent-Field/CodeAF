package store

import (
	"context"
	"database/sql"
	"strings"
	"unicode"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// SettleAsk closes an open Ask that events have answered (what it
// recommended came true), without an answer from the person. It logs why on
// the Topic, takes the Topic's expected revision and re-derives its state
// from what is still open. A closed Ask is ErrStale; another scope's is
// ErrNotFound.
func (s *Store) SettleAsk(ctx context.Context, scope ab.Scope, expectedRev int64, id, why string) (ab.Topic, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return ab.Topic{}, err
	}
	var topicID string
	err := s.write(ctx, func(tx *sql.Tx) error {
		a, err := loadAsk(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if !a.Open() {
			return ErrStale
		}
		t, err := tpLoad(ctx, tx, scope, a.TopicID)
		if err != nil {
			return err
		}
		if t.Rev != expectedRev {
			return ErrStale
		}
		topicID = t.ID
		now := s.tpNow(ctx)
		if _, err := tx.ExecContext(ctx, `UPDATE asks SET closed_at = ? WHERE id = ? AND scope = ?`, ms(now), id, string(scope)); err != nil {
			return err
		}
		if err := tpEvent(ctx, tx, t.ID, now, ab.TopicEvent{Kind: ab.EventAskAnswered, To: why, Note: id}); err != nil {
			return err
		}
		if t.State.Open() {
			var open int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM asks WHERE topic_id = ? AND scope = ? AND closed_at = 0 AND kind != ?`,
				t.ID, string(scope), AskChannelCreate).Scan(&open); err != nil {
				return err
			}
			if err := moveTopicState(ctx, tx, &t, DeriveState(t.Kind, open > 0, t.Next, now), now, ""); err != nil {
				return err
			}
		}
		prev := t.Rev
		t.Rev++
		t.UpdatedAt = now
		return tpSave(ctx, tx, t, prev)
	})
	if err != nil {
		return ab.Topic{}, err
	}
	return s.GetTopic(ctx, scope, topicID)
}

// ChoiceTokens are the distinctive tokens of an Ask's recommended choice:
// its words that carry a digit (a flight, a booking or invoice id, an amount,
// a time). "Take QX902" gives [qx902]; "Roll back" gives none.
func ChoiceTokens(choice string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(choice)) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '$' })
		if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			out = append(out, w)
		}
	}
	return out
}

// ChoiceCameTrue reports whether every distinctive token of a recommended
// choice is in one of the values: the choice is now a fact. A choice with
// no distinctive token never comes true this way.
func ChoiceCameTrue(choice string, values []string) bool {
	toks := ChoiceTokens(choice)
	if len(toks) == 0 {
		return false
	}
	for _, v := range values {
		low, all := strings.ToLower(v), true
		for _, tk := range toks {
			all = all && strings.Contains(low, tk)
		}
		if all {
			return true
		}
	}
	return false
}
