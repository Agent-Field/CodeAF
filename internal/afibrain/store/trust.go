package store

// trust.go is trust per action type on the Automations ladder
// (internal/automation): asks first until the first go, earning on the go's
// that follow, trusted after automation.TrustAfter go's or one "always".
// "Don't do this again" and undo put it back to asks first with the count at
// zero, the same as automation's "not right".

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// TrustLevel is how far the person lets Afi do one action type alone.
type TrustLevel struct {
	Scope      afibrain.Scope   `json:"scope"`
	ActionType string           `json:"actionType"`
	Level      automation.Trust `json:"level"`
	Approved   int              `json:"approved"`
	UpdatedAt  time.Time        `json:"updatedAt"`
}

// TrustOf reads the ladder for an action type; one never approved asks first.
func (s *Store) TrustOf(ctx context.Context, scope afibrain.Scope, actionType string) (TrustLevel, error) {
	if !scope.Valid() {
		return TrustLevel{}, afibrain.ErrScopeWall
	}
	return trustOf(ctx, s.db, scope, strings.TrimSpace(actionType))
}

// RecordApproval is one go on an action type: always ("Go, and stop asking")
// or the TrustAfter-th go makes it trusted, any other go makes it earning. A
// go never lowers a trusted action type (a trusted automation never asks, so
// no go reaches it there); only Demote does.
func (s *Store) RecordApproval(ctx context.Context, scope afibrain.Scope, actionType string, always bool) (TrustLevel, error) {
	actionType = strings.TrimSpace(actionType)
	if !scope.Valid() {
		return TrustLevel{}, afibrain.ErrScopeWall
	}
	if actionType == "" {
		return TrustLevel{}, errors.New("afibrain: trust needs an action type")
	}
	now := s.now()
	var out TrustLevel
	err := s.write(ctx, func(tx *sql.Tx) error {
		cur, err := trustOf(ctx, tx, scope, actionType)
		if err != nil {
			return err
		}
		cur.Approved++
		switch {
		case always || cur.Approved >= automation.TrustAfter || cur.Level == automation.TrustTrusted:
			cur.Level = automation.TrustTrusted
		default:
			cur.Level = automation.TrustEarning
		}
		cur.UpdatedAt = now
		out = cur
		return putTrust(ctx, tx, cur)
	})
	return out, err
}

// Demote is "Don't do this again" or an undo: the action type goes back to
// asks first with no approvals, and an ask policy records why. origin is
// PolicyDismissal or PolicyUndo.
func (s *Store) Demote(ctx context.Context, scope afibrain.Scope, actionType, origin string) (TrustLevel, error) {
	actionType = strings.TrimSpace(actionType)
	if !scope.Valid() {
		return TrustLevel{}, afibrain.ErrScopeWall
	}
	if actionType == "" {
		return TrustLevel{}, errors.New("afibrain: trust needs an action type")
	}
	if origin != PolicyDismissal && origin != PolicyUndo {
		return TrustLevel{}, fmt.Errorf("afibrain: demote comes from a dismissal or an undo, not %q", origin)
	}
	if err := s.ensureMemory(ctx); err != nil {
		return TrustLevel{}, err
	}
	now := s.now()
	out := TrustLevel{Scope: scope, ActionType: actionType, Level: automation.TrustAsksFirst, UpdatedAt: now}
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := putTrust(ctx, tx, out); err != nil {
			return err
		}
		_, err := recordPolicy(ctx, tx, scope, Policy{ActionType: actionType, Effect: EffectAsk, Origin: origin}, now)
		return err
	})
	return out, err
}

// TrustLevels lists every action type with a recorded ladder in scope.
func (s *Store) TrustLevels(ctx context.Context, scope afibrain.Scope) ([]TrustLevel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT action_type, level, approved, updated_at FROM trust WHERE scope = ? ORDER BY action_type`, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrustLevel
	for rows.Next() {
		t := TrustLevel{Scope: scope}
		var level string
		var updated int64
		if err := rows.Scan(&t.ActionType, &level, &t.Approved, &updated); err != nil {
			return nil, err
		}
		t.Level, t.UpdatedAt = automation.Trust(level), fromMS(updated)
		out = append(out, t)
	}
	return out, rows.Err()
}

func trustOf(ctx context.Context, q queryer, scope afibrain.Scope, actionType string) (TrustLevel, error) {
	t := TrustLevel{Scope: scope, ActionType: actionType, Level: automation.TrustAsksFirst}
	var level string
	var updated int64
	err := q.QueryRowContext(ctx, `SELECT level, approved, updated_at FROM trust WHERE scope = ? AND action_type = ?`, string(scope), actionType).
		Scan(&level, &t.Approved, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return t, nil
	}
	if err != nil {
		return TrustLevel{}, err
	}
	t.Level, t.UpdatedAt = automation.Trust(level), fromMS(updated)
	return t, nil
}

func putTrust(ctx context.Context, tx *sql.Tx, t TrustLevel) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO trust (scope, action_type, level, approved, updated_at) VALUES (?,?,?,?,?)
		ON CONFLICT(scope, action_type) DO UPDATE SET level = excluded.level, approved = excluded.approved, updated_at = excluded.updated_at`,
		string(t.Scope), t.ActionType, string(t.Level), t.Approved, ms(t.UpdatedAt))
	return err
}
