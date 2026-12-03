package memory

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// PatternTimes and PatternWindow: the same action this many times inside the
// window is a pattern worth suggesting as an Automation.
const (
	PatternTimes  = 3
	PatternWindow = 28 * 24 * time.Hour
)

// Pattern is a repeated learned action, offered as a suggested Automation.
type Pattern struct {
	ActionType string            `json:"actionType"`
	Match      map[string]string `json:"match,omitempty"`
	Effect     string            `json:"effect"`
	Times      int               `json:"times"`
	Suggestion string            `json:"suggestion"`
}

// Reflection is what the nightly job found and did.
type Reflection struct {
	DueTomorrow []store.Commitment `json:"dueTomorrow"`
	Broken      []store.Commitment `json:"broken"`
	Patterns    []Pattern          `json:"patterns"`
	Retired     int                `json:"retired"`
}

// Reflect runs the nightly memory jobs for scope at now: tomorrow's promises
// (in now's location), open promises past due marked broken, repeated actions
// found as patterns, and inferred facts whose decayed confidence fell below
// MinConfidence retired (they stay as history).
func Reflect(ctx context.Context, st *store.Store, scope afibrain.Scope, now time.Time) (Reflection, error) {
	if !scope.Valid() {
		return Reflection{}, afibrain.ErrScopeWall
	}
	var r Reflection
	y, m, d := now.Date()
	start := time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
	due, err := st.DueBetween(ctx, scope, start, time.Date(y, m, d+2, 0, 0, 0, 0, now.Location()))
	if err != nil {
		return r, err
	}
	r.DueTomorrow = due

	open, err := st.OpenCommitments(ctx, scope, store.CommitmentFilter{})
	if err != nil {
		return r, err
	}
	for _, c := range open {
		if !Overdue(c, now) {
			continue
		}
		broken, err := st.UpdateCommitment(ctx, scope, c.ID, c.Rev, store.CommitmentPatch{Status: store.CommitmentBroken})
		if errors.Is(err, store.ErrStale) {
			continue // changed under us; the next run sees it fresh
		}
		if err != nil {
			return r, err
		}
		r.Broken = append(r.Broken, broken)
	}

	pols, err := st.Policies(ctx, scope)
	if err != nil {
		return r, err
	}
	r.Patterns = FindPatterns(pols, now)

	facts, err := st.CurrentFacts(ctx, scope, store.FactFilter{Origin: afibrain.OriginInferred})
	if err != nil {
		return r, err
	}
	for _, f := range facts {
		if !Retirable(f, now) {
			continue
		}
		if err := st.RetireFact(ctx, scope, f.ID, now); err != nil {
			if errors.Is(err, store.ErrStale) || errors.Is(err, store.ErrNotFound) {
				continue
			}
			return r, err
		}
		r.Retired++
	}
	return r, nil
}

// Overdue reports whether an open commitment's due time has passed.
func Overdue(c store.Commitment, now time.Time) bool {
	return c.Status == store.CommitmentOpen && c.DueAt != nil && c.DueAt.Before(now)
}

// Retirable reports whether a current inferred fact's confidence decayed
// below MinConfidence at now.
func Retirable(f store.MemoryFact, now time.Time) bool {
	return f.Current() && f.Origin == afibrain.OriginInferred && DecayedConfidence(f, now) < MinConfidence
}

// FindPatterns is every policy recorded at least PatternTimes times inside
// PatternWindow before now, most frequent first.
func FindPatterns(policies []store.Policy, now time.Time) []Pattern {
	var out []Pattern
	for _, p := range policies {
		n := 0
		for _, at := range p.SeenAt {
			if !at.After(now) && now.Sub(at) <= PatternWindow {
				n++
			}
		}
		if n < PatternTimes {
			continue
		}
		out = append(out, Pattern{ActionType: p.ActionType, Match: p.Match, Effect: p.Effect, Times: n, Suggestion: suggestion(p)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Times > out[j].Times })
	return out
}

// suggestion is the plain-words Automation a pattern suggests.
func suggestion(p store.Policy) string {
	action := strings.ReplaceAll(strings.TrimSpace(p.ActionType), "_", " ")
	var line string
	switch p.Effect {
	case store.EffectAct:
		line = "Always " + action
	case store.EffectAsk:
		line = "Ask before you " + action
	case store.EffectTell:
		line = "Tell me when you " + action
	default: // skip, suppress
		line = "Never " + action
	}
	if len(p.Match) == 0 {
		return line
	}
	keys := make([]string, 0, len(p.Match))
	for k := range p.Match {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	conds := make([]string, len(keys))
	for i, k := range keys {
		conds[i] = k + " is " + p.Match[k]
	}
	return line + " when " + strings.Join(conds, " and ")
}
