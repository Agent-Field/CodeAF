package store

// proposals.go remembers every channel Afi proposed ("Start #money for these
// 3 threads?"), so a name is proposed at most once and a "no" is never asked
// again. The table is added by ensureProposals (migrate_run.go).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Proposal statuses.
const (
	ProposalPending  = "pending"
	ProposalAccepted = "accepted"
	ProposalDeclined = "declined"
	// ProposalClosed: the Ask closed unanswered (its thread closed).
	ProposalClosed = "closed"
)

// ErrProposed refuses a second proposal of the same channel name.
var ErrProposed = errors.New("afibrain: that channel was already proposed")

// ChannelProposal is one proposed channel and the Ask that carries it.
type ChannelProposal struct {
	Scope      ab.Scope   `json:"scope"`
	Name       string     `json:"name"`
	AskID      string     `json:"askId,omitempty"`
	AnchorID   string     `json:"anchorId,omitempty"`
	ThreadIDs  []string   `json:"threadIds"`
	Status     string     `json:"status"`
	ProposedAt time.Time  `json:"proposedAt"`
	SettledAt  *time.Time `json:"settledAt,omitempty"`
}

// AddProposal records a proposal; a name already proposed in the scope is
// refused with ErrProposed.
func (s *Store) AddProposal(ctx context.Context, p ChannelProposal) error {
	if err := s.ensureProposals(ctx); err != nil {
		return err
	}
	p.Name = ab.ChannelName(p.Name)
	if !p.Scope.Valid() || p.Name == "" {
		return errors.New("afibrain: a proposal needs a scope and a channel name")
	}
	if p.Status == "" {
		p.Status = ProposalPending
	}
	ids, err := json.Marshal(p.ThreadIDs)
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO channel_proposals(scope, name, ask_id, anchor_id, thread_ids, status, proposed_at, settled_at)
 VALUES (?,?,?,?,?,?,?,?)`, string(p.Scope), p.Name, p.AskID, p.AnchorID, string(ids), p.Status, ms(s.tpNow(ctx)), msp(p.SettledAt))
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return ErrProposed
		}
		return err
	})
}

// Proposals lists the scope's channel proposals, oldest first.
func (s *Store) Proposals(ctx context.Context, scope ab.Scope) ([]ChannelProposal, error) {
	if err := s.ensureProposals(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT scope, name, ask_id, anchor_id, thread_ids, status, proposed_at, settled_at
 FROM channel_proposals WHERE scope = ? ORDER BY proposed_at, rowid`, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChannelProposal
	for rows.Next() {
		var p ChannelProposal
		var sc, ids string
		var at, settled int64
		if err := rows.Scan(&sc, &p.Name, &p.AskID, &p.AnchorID, &ids, &p.Status, &at, &settled); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ids), &p.ThreadIDs); err != nil {
			return nil, err
		}
		p.Scope, p.ProposedAt, p.SettledAt = ab.Scope(sc), fromMS(at), fromMSP(settled)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SettleProposal moves a pending proposal to its outcome. A proposal that is
// no longer pending is left alone and reports ErrStale.
func (s *Store) SettleProposal(ctx context.Context, scope ab.Scope, name, status string) error {
	if err := s.ensureProposals(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE channel_proposals SET status = ?, settled_at = ? WHERE scope = ? AND name = ? AND status = ?`,
			status, ms(s.tpNow(ctx)), string(scope), ab.ChannelName(name), ProposalPending)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrStale
		}
		return nil
	})
}
