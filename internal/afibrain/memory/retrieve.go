// Package memory is Afi's memory above the store: retrieval scoring, decay,
// the nightly reflection, the "What Afi remembers" view and the migration of
// the person's memory notes into facts.
package memory

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Retrieval weights (Generative Agents): each part is 0..1.
const (
	WeightRecency    = 1.0
	WeightImportance = 1.0
	WeightRelevance  = 1.5
)

// DefaultK is how many facts go into a triage or compose prompt.
const DefaultK = 8

// MinConfidence is the decayed confidence below which a fact is not retrieved.
const MinConfidence = 0.4

// recencyBase is the hourly recency factor.
const recencyBase = 0.995

// weeklyDecay is the weekly confidence factor of an inferred fact.
const weeklyDecay = 0.98

// Query is what retrieval looks for: entities (handles, orgs, thread or topic
// keys) and free text.
type Query struct {
	Entities []string
	Text     string
	K        int
}

// Parts are the normalized parts of a score.
type Parts struct {
	Recency    float64 `json:"recency"`
	Importance float64 `json:"importance"`
	Relevance  float64 `json:"relevance"`
}

// Scored is one retrieved fact with its score.
type Scored struct {
	Fact  store.MemoryFact `json:"fact"`
	Score float64          `json:"score"`
	Parts Parts            `json:"parts"`
}

// Decay is a fact's confidence after weeks without reconfirmation: inferred
// facts lose 2% a week; the person's facts never decay.
func Decay(conf float64, origin string, weeksSinceReconfirm float64) float64 {
	if origin != afibrain.OriginInferred || weeksSinceReconfirm <= 0 {
		return conf
	}
	return conf * math.Pow(weeklyDecay, weeksSinceReconfirm)
}

// DecayedConfidence is f's confidence at now.
func DecayedConfidence(f store.MemoryFact, now time.Time) float64 {
	return Decay(f.Confidence, f.Origin, now.Sub(f.Reconfirmed()).Hours()/(24*7))
}

// Eligible reports whether f may be retrieved at now: current, valid now and
// confident enough after decay.
func Eligible(f store.MemoryFact, now time.Time) bool {
	if !f.Current() {
		return false
	}
	if f.ValidTo != nil && !f.ValidTo.After(now) {
		return false
	}
	if f.ValidFrom != nil && f.ValidFrom.After(now) {
		return false
	}
	return DecayedConfidence(f, now) >= MinConfidence
}

// Score is the pure retrieval score of f for q at now.
func Score(f store.MemoryFact, q Query, now time.Time) Scored {
	last := f.LastAccessAt
	if last.IsZero() {
		last = f.RecordedAt
	}
	hours := math.Max(0, now.Sub(last).Hours())
	p := Parts{
		Recency:    math.Pow(recencyBase, hours),
		Importance: float64(f.Importance.Clamp()) / float64(afibrain.ImportanceCritical),
		Relevance:  relevance(f, q),
	}
	return Scored{Fact: f, Parts: p, Score: WeightRecency*p.Recency + WeightImportance*p.Importance + WeightRelevance*p.Relevance}
}

// Retrieve is the top-k facts in scope for q at now, best first. It touches
// what it returns.
func Retrieve(ctx context.Context, st *store.Store, scope afibrain.Scope, q Query, now time.Time) ([]Scored, error) {
	if !scope.Valid() {
		return nil, afibrain.ErrScopeWall
	}
	facts, err := st.CurrentFacts(ctx, scope, store.FactFilter{})
	if err != nil {
		return nil, err
	}
	var out []Scored
	for _, f := range facts {
		if f.Scope != scope || !Eligible(f, now) {
			continue
		}
		out = append(out, Score(f, q, now))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Fact.ID < out[j].Fact.ID
	})
	k := q.K
	if k <= 0 {
		k = DefaultK
	}
	if len(out) > k {
		out = out[:k]
	}
	ids := make([]string, len(out))
	for i, s := range out {
		ids[i] = s.Fact.ID
	}
	if err := st.Touch(ctx, scope, ids, now); err != nil {
		return nil, err
	}
	return out, nil
}

// relevance is entity overlap (the share of query entities the fact's subject
// or value names) plus lexical Jaccard overlap, capped at 1.
func relevance(f store.MemoryFact, q Query) float64 {
	factTokens := tokens(f.Subject + " " + f.Predicate + " " + f.Value)
	var entity float64
	if len(q.Entities) > 0 {
		subject := tokens(f.Subject)
		value := tokens(f.Value)
		hit, n := 0, 0
		for _, e := range q.Entities {
			et := tokens(e)
			if len(et) == 0 {
				continue
			}
			n++
			if equalTokens(subject, et) || containsRun(value, et) {
				hit++
			}
		}
		if n > 0 {
			entity = float64(hit) / float64(n)
		}
	}
	return math.Min(1, entity+jaccard(tokens(q.Text), factTokens))
}

// tokens lower-cases text and splits it on anything not a letter or digit,
// dropping one-character pieces ("@rhea" → "rhea").
func tokens(text string) []string {
	parts := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := parts[:0]
	for _, p := range parts {
		if len([]rune(p)) > 1 {
			out = append(out, p)
		}
	}
	return out
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// containsRun reports whether needle appears as consecutive tokens in hay.
func containsRun(hay, needle []string) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		if equalTokens(hay[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

func jaccard(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	set := map[string]uint8{}
	for _, t := range a {
		set[t] |= 1
	}
	for _, t := range b {
		set[t] |= 2
	}
	both := 0
	for _, v := range set {
		if v == 3 {
			both++
		}
	}
	return float64(both) / float64(len(set))
}
