package store

// policies.go is procedural memory: rules learned from Ask answers,
// dismissals and undo. One row per (scope, action type, match); recording it
// again climbs its count. Policies feed the Decide step; they never override
// engine rules.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
)

// Policy effects.
const (
	EffectAct      = "act"
	EffectAsk      = "ask"
	EffectTell     = "tell"
	EffectSkip     = "skip"
	EffectSuppress = "suppress"
)

// Policy origins.
const (
	PolicyAnswer    = "answer"
	PolicyDismissal = "dismissal"
	PolicyUndo      = "undo"
	PolicyExplicit  = "explicit"
)

// policySeenKeep is how many recent record times a policy keeps.
const policySeenKeep = 16

// Policy is one learned rule.
type Policy struct {
	ID         string            `json:"id"`
	Scope      afibrain.Scope    `json:"scope"`
	ActionType string            `json:"actionType"`
	Match      map[string]string `json:"match,omitempty"`
	Effect     string            `json:"effect"`
	Weight     float64           `json:"weight"`
	Origin     string            `json:"origin"`
	Count      int               `json:"count"`
	// SeenAt are the most recent times it was recorded, oldest first.
	SeenAt    []time.Time `json:"seenAt,omitempty"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

func validEffect(e string) bool {
	switch e {
	case EffectAct, EffectAsk, EffectTell, EffectSkip, EffectSuppress:
		return true
	}
	return false
}

func validPolicyOrigin(o string) bool {
	switch o {
	case PolicyAnswer, PolicyDismissal, PolicyUndo, PolicyExplicit:
		return true
	}
	return false
}

// RecordPolicy upserts on (scope, action type, match). The same effect climbs
// the count; a different effect replaces it and restarts the count at 1.
func (s *Store) RecordPolicy(ctx context.Context, scope afibrain.Scope, p Policy) (Policy, error) {
	if !scope.Valid() {
		return Policy{}, afibrain.ErrScopeWall
	}
	if err := s.ensureMemory(ctx); err != nil {
		return Policy{}, err
	}
	var out Policy
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = recordPolicy(ctx, tx, scope, p, s.now())
		return err
	})
	return out, err
}

func recordPolicy(ctx context.Context, tx *sql.Tx, scope afibrain.Scope, p Policy, now time.Time) (Policy, error) {
	p.ActionType = strings.TrimSpace(p.ActionType)
	if p.ActionType == "" {
		return Policy{}, errors.New("afibrain: a policy needs an action type")
	}
	if !validEffect(p.Effect) {
		return Policy{}, fmt.Errorf("afibrain: unknown policy effect %q", p.Effect)
	}
	if !validPolicyOrigin(p.Origin) {
		return Policy{}, fmt.Errorf("afibrain: unknown policy origin %q", p.Origin)
	}
	if p.Weight <= 0 {
		p.Weight = 1
	}
	match, err := canonicalMatch(p.Match)
	if err != nil {
		return Policy{}, err
	}
	cur, err := scanPolicy(tx.QueryRowContext(ctx, selectPolicy+` WHERE scope = ? AND action_type = ? AND match = ?`, string(scope), p.ActionType, match))
	if errors.Is(err, ErrNotFound) {
		id := newMemoryID("pol")
		seen, _ := json.Marshal([]int64{ms(now)})
		if _, err := tx.ExecContext(ctx, `INSERT INTO policies (id, scope, action_type, match, effect, weight, origin, count, created_at, updated_at, seen_at)
			VALUES (?,?,?,?,?,?,?,1,?,?,?)`, id, string(scope), p.ActionType, match, p.Effect, p.Weight, p.Origin, ms(now), ms(now), string(seen)); err != nil {
			return Policy{}, err
		}
		return scanPolicy(tx.QueryRowContext(ctx, selectPolicy+` WHERE id = ? AND scope = ?`, id, string(scope)))
	}
	if err != nil {
		return Policy{}, err
	}
	count, seenAt := cur.Count+1, append(cur.SeenAt, now)
	if cur.Effect != p.Effect {
		count, seenAt = 1, []time.Time{now}
	}
	if len(seenAt) > policySeenKeep {
		seenAt = seenAt[len(seenAt)-policySeenKeep:]
	}
	seen := make([]int64, len(seenAt))
	for i, t := range seenAt {
		seen[i] = ms(t)
	}
	raw, _ := json.Marshal(seen)
	if _, err := tx.ExecContext(ctx, `UPDATE policies SET effect = ?, origin = ?, weight = ?, count = ?, seen_at = ?, updated_at = ? WHERE id = ? AND scope = ?`,
		p.Effect, p.Origin, p.Weight, count, string(raw), ms(now), cur.ID, string(scope)); err != nil {
		return Policy{}, err
	}
	return scanPolicy(tx.QueryRowContext(ctx, selectPolicy+` WHERE id = ? AND scope = ?`, cur.ID, string(scope)))
}

// PoliciesFor lists the policies for one action type in scope.
func (s *Store) PoliciesFor(ctx context.Context, scope afibrain.Scope, actionType string) ([]Policy, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return nil, err
	}
	return queryPolicies(ctx, s.db, selectPolicy+` WHERE scope = ? AND action_type = ? ORDER BY count DESC, updated_at DESC, id`, string(scope), actionType)
}

// Policies lists every policy in scope, most recorded first.
func (s *Store) Policies(ctx context.Context, scope afibrain.Scope) ([]Policy, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return nil, err
	}
	return queryPolicies(ctx, s.db, selectPolicy+` WHERE scope = ? ORDER BY action_type, count DESC, id`, string(scope))
}

const selectPolicy = `SELECT id, scope, action_type, match, effect, weight, origin, count, seen_at, created_at, updated_at FROM policies`

func scanPolicy(r rowScanner) (Policy, error) {
	var p Policy
	var scope, match, seen string
	var created, updated int64
	err := r.Scan(&p.ID, &scope, &p.ActionType, &match, &p.Effect, &p.Weight, &p.Origin, &p.Count, &seen, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Policy{}, ErrNotFound
	}
	if err != nil {
		return Policy{}, err
	}
	p.Scope = afibrain.Scope(scope)
	if err := json.Unmarshal([]byte(match), &p.Match); err != nil {
		return Policy{}, err
	}
	if len(p.Match) == 0 {
		p.Match = nil
	}
	var stamps []int64
	if err := json.Unmarshal([]byte(seen), &stamps); err != nil {
		return Policy{}, err
	}
	for _, v := range stamps {
		p.SeenAt = append(p.SeenAt, fromMS(v))
	}
	p.CreatedAt, p.UpdatedAt = fromMS(created), fromMS(updated)
	return p, nil
}

func queryPolicies(ctx context.Context, q queryer, query string, args ...any) ([]Policy, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Policy
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// canonicalMatch is the match as JSON with lower-cased, trimmed keys and
// trimmed values; encoding/json sorts map keys, so equal matches are equal text.
func canonicalMatch(m map[string]string) (string, error) {
	clean := make(map[string]string, len(m))
	for k, v := range m {
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		clean[k] = v
	}
	raw, err := json.Marshal(clean)
	return string(raw), err
}
