package memory

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

var bg = context.Background()

const me = afibrain.ScopePersonal

var t0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

func openStore(t *testing.T, now time.Time) (*store.Store, *time.Time) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := now
	st.SetClock(func() time.Time { return clock })
	return st, &clock
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func TestDecay(t *testing.T) {
	cases := []struct {
		name   string
		conf   float64
		origin string
		weeks  float64
		want   float64
	}{
		{"user never decays", 1, afibrain.OriginUser, 52, 1},
		{"migrated never decays", 1, afibrain.OriginMigrated, 52, 1},
		{"inferred fresh", 0.9, afibrain.OriginInferred, 0, 0.9},
		{"inferred ten weeks", 0.9, afibrain.OriginInferred, 10, 0.7353},    // 0.9 × 0.98^10
		{"inferred thirty weeks", 0.5, afibrain.OriginInferred, 30, 0.2727}, // 0.5 × 0.98^30
	}
	for _, c := range cases {
		if got := Decay(c.conf, c.origin, c.weeks); !near(got, c.want) {
			t.Errorf("%s: Decay = %.4f, want %.4f", c.name, got, c.want)
		}
	}
}

func TestScoreParts(t *testing.T) {
	f := store.MemoryFact{Importance: afibrain.ImportanceHigh, LastAccessAt: t0.Add(-10 * time.Hour)}
	f.Subject, f.Predicate, f.Value = "@rhea", "role", "AI governance lead at Northwind"
	f.Confidence, f.Origin, f.RecordedAt = 0.9, afibrain.OriginInferred, t0.Add(-48*time.Hour)

	got := Score(f, Query{Entities: []string{"@Rhea"}}, t0)
	// recency 0.995^10, importance 2/3, relevance 1 (the only entity matches).
	if !near(got.Parts.Recency, 0.95111) || !near(got.Parts.Importance, 0.66667) || !near(got.Parts.Relevance, 1) {
		t.Fatalf("parts %+v", got.Parts)
	}
	if !near(got.Score, 0.95111+0.66667+1.5) {
		t.Fatalf("score %.4f", got.Score)
	}

	// Lexical only: query {northwind, governance} vs 7 fact tokens, 2 shared → 2/7.
	lex := Score(f, Query{Text: "Northwind governance"}, t0)
	if !near(lex.Parts.Relevance, 2.0/7.0) {
		t.Fatalf("lexical relevance %.4f", lex.Parts.Relevance)
	}
	// No access yet: recency counts from when it was recorded.
	f.LastAccessAt = time.Time{}
	if r := Score(f, Query{}, t0).Parts.Recency; !near(r, math.Pow(0.995, 48)) {
		t.Fatalf("recency from recorded_at %.4f", r)
	}
}

// Retrieval ranks a fresh relevant fact above a stale irrelevant one, and never
// returns a superseded, expired, low-confidence or other-space fact.
func TestRetrieveRanksAndFilters(t *testing.T) {
	st, clock := openStore(t, t0.Add(-60*24*time.Hour))
	add := func(scope afibrain.Scope, in store.MemoryInput) store.MemoryFact {
		t.Helper()
		f, err := st.AddFact(bg, scope, in)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	stale := add(me, store.MemoryInput{Subject: "@dana", Predicate: "likes", Value: "jazz", Confidence: 1, Origin: afibrain.OriginUser})
	decayed := add(me, store.MemoryInput{Subject: "@rhea", Predicate: "team", Value: "governance", Confidence: 0.45, Origin: afibrain.OriginInferred})
	*clock = t0.Add(-time.Hour)
	fresh := add(me, store.MemoryInput{Subject: "@rhea", Predicate: "role", Value: "AI governance lead", Confidence: 0.9, Importance: afibrain.ImportanceHigh, Origin: afibrain.OriginInferred})
	old := add(me, store.MemoryInput{Subject: "@rhea", Predicate: "city", Value: "Houston", Origin: afibrain.OriginInferred})
	add(me, store.MemoryInput{Subject: "@rhea", Predicate: "city", Value: "Austin", Origin: afibrain.OriginInferred})
	past := t0.Add(-time.Minute)
	expired := add(me, store.MemoryInput{Subject: "@rhea", Predicate: "travelling", Value: "in Oslo", ValidTo: &past, Origin: afibrain.OriginUser})
	weak := add(me, store.MemoryInput{Subject: "@rhea", Predicate: "maybe", Value: "golf", Confidence: 0.3, Origin: afibrain.OriginInferred})
	other := add(afibrain.OrgScope("acme"), store.MemoryInput{Subject: "@rhea", Predicate: "role", Value: "org secret", Origin: afibrain.OriginUser})
	*clock = t0

	got, err := Retrieve(bg, st, me, Query{Entities: []string{"@rhea"}, Text: "governance role"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for i, g := range got {
		ids[g.Fact.ID] = i
	}
	for _, f := range []store.MemoryFact{decayed, old, expired, weak, other} {
		if _, ok := ids[f.ID]; ok {
			t.Errorf("retrieved %s %s=%s", f.Subject, f.Predicate, f.Value)
		}
	}
	fi, okF := ids[fresh.ID]
	si, okS := ids[stale.ID]
	if !okF || !okS || fi > si || fi != 0 {
		t.Fatalf("ranking %+v", got)
	}
	// Retrieval touches what it returned.
	touched, _ := st.FactByID(bg, me, fresh.ID)
	if !touched.LastAccessAt.Equal(t0) {
		t.Fatalf("not touched: %v", touched.LastAccessAt)
	}

	if top1, _ := Retrieve(bg, st, me, Query{Entities: []string{"@rhea"}, K: 1}, t0); len(top1) != 1 {
		t.Fatalf("k=1 gave %d", len(top1))
	}
}
