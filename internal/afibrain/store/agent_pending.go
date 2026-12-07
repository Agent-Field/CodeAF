package store

// agent_pending.go is the agent channel's pending changes: a steer that would
// loosen the job (raise its budget, let it act alone) is kept here, as the
// proposal the person saw, until they say yes or no. A no is remembered, so
// the same proposal is not asked twice.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Pending change states. Open is unsettled.
const (
	PendingOpen     = ""
	PendingApproved = "approved"
	PendingDeclined = "declined"
	PendingStale    = "stale"
)

// PendingChange is one steer waiting for the person's answer.
type PendingChange struct {
	ID        string          `json:"id"`
	Scope     ab.Scope        `json:"scope"`
	ChannelID string          `json:"channelId"`
	Proposed  json.RawMessage `json:"proposed"`
	Why       string          `json:"why"`
	// Change is the question the person is asked ("Raise #news's budget to
	// $5 a month?").
	Change string `json:"change"`
	// Hash names the proposal, so the same one is never asked twice.
	Hash string `json:"hash"`
	// BaseRev is the revision of the job's Automation the proposal was made
	// against; a later change makes it stale.
	BaseRev   int64     `json:"baseRev"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	SettledAt time.Time `json:"settledAt,omitzero"`
}

const pendingCols = `id, scope, channel_id, proposed_json, why, change, hash, base_rev, status, created_at, settled_at`

func scanPending(row rowScanner) (PendingChange, error) {
	var p PendingChange
	var scope, proposed string
	var created, settled int64
	err := row.Scan(&p.ID, &scope, &p.ChannelID, &proposed, &p.Why, &p.Change, &p.Hash, &p.BaseRev, &p.Status, &created, &settled)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingChange{}, ErrNotFound
	}
	if err != nil {
		return PendingChange{}, err
	}
	p.Scope, p.Proposed = ab.Scope(scope), json.RawMessage(proposed)
	p.CreatedAt = fromMS(created)
	if settled > 0 {
		p.SettledAt = fromMS(settled)
	}
	return p, nil
}

// ProposePending keeps a proposal for the person's answer. An open one for
// the same channel and hash is answered instead of a second row, so asking
// again shows the same card.
func (s *Store) ProposePending(ctx context.Context, scope ab.Scope, p PendingChange) (PendingChange, error) {
	if !scope.Valid() {
		return PendingChange{}, ab.ErrScopeWall
	}
	if strings.TrimSpace(p.ChannelID) == "" || len(p.Proposed) == 0 {
		return PendingChange{}, errors.New("afibrain: a pending change needs its channel and proposal")
	}
	if err := s.ensureAgent(ctx); err != nil {
		return PendingChange{}, err
	}
	var out PendingChange
	err := s.write(ctx, func(tx *sql.Tx) error {
		cur, err := scanPending(tx.QueryRowContext(ctx, `SELECT `+pendingCols+` FROM agent_pending
  WHERE scope = ? AND channel_id = ? AND hash = ? AND status = '' ORDER BY created_at DESC LIMIT 1`,
			string(scope), p.ChannelID, p.Hash))
		if err == nil {
			out = cur
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		p.ID, p.Scope, p.Status, p.CreatedAt, p.SettledAt = tpNewID("pend_"), scope, PendingOpen, fromMS(ms(s.now())), time.Time{}
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_pending (`+pendingCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,0)`,
			p.ID, string(scope), p.ChannelID, string(p.Proposed), p.Why, p.Change, p.Hash, p.BaseRev, p.Status, ms(p.CreatedAt))
		out = p
		return err
	})
	return out, err
}

// GetPending reads one pending change in scope (ErrNotFound outside it).
func (s *Store) GetPending(ctx context.Context, scope ab.Scope, id string) (PendingChange, error) {
	if err := s.ensureAgent(ctx); err != nil {
		return PendingChange{}, err
	}
	return scanPending(s.db.QueryRowContext(ctx, `SELECT `+pendingCols+` FROM agent_pending WHERE id = ? AND scope = ?`, id, string(scope)))
}

// Declined reports whether the person already said no to this proposal on
// this channel.
func (s *Store) Declined(ctx context.Context, scope ab.Scope, channelID, hash string) (bool, error) {
	if err := s.ensureAgent(ctx); err != nil {
		return false, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_pending WHERE scope = ? AND channel_id = ? AND hash = ? AND status = ?`,
		string(scope), channelID, hash, PendingDeclined).Scan(&n)
	return n > 0, err
}

// SettlePending answers an open pending change: approved, declined or
// stale. One already settled is ErrStale; one outside scope ErrNotFound.
func (s *Store) SettlePending(ctx context.Context, scope ab.Scope, id, status string) (PendingChange, error) {
	switch status {
	case PendingApproved, PendingDeclined, PendingStale:
	default:
		return PendingChange{}, errors.New("afibrain: a pending change settles as approved, declined or stale")
	}
	if err := s.ensureAgent(ctx); err != nil {
		return PendingChange{}, err
	}
	var out PendingChange
	err := s.write(ctx, func(tx *sql.Tx) error {
		cur, err := scanPending(tx.QueryRowContext(ctx, `SELECT `+pendingCols+` FROM agent_pending WHERE id = ? AND scope = ?`, id, string(scope)))
		if err != nil {
			return err
		}
		if cur.Status != PendingOpen {
			return ErrStale
		}
		now := fromMS(ms(s.now()))
		if _, err := tx.ExecContext(ctx, `UPDATE agent_pending SET status = ?, settled_at = ? WHERE id = ? AND scope = ? AND status = ''`,
			status, ms(now), id, string(scope)); err != nil {
			return err
		}
		cur.Status, cur.SettledAt = status, now
		out = cur
		return nil
	})
	return out, err
}

// ReopenPending undoes an approval whose change could not be applied, so the
// person can answer it again.
func (s *Store) ReopenPending(ctx context.Context, scope ab.Scope, id string) error {
	if err := s.ensureAgent(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE agent_pending SET status = '', settled_at = 0 WHERE id = ? AND scope = ? AND status = ?`,
			id, string(scope), PendingApproved)
		return err
	})
}
