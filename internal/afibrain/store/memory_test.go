package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
)

var memCtx = context.Background()

const memScope = afibrain.ScopePersonal

func memInferred(subject, predicate, value string) MemoryInput {
	return MemoryInput{Subject: subject, Predicate: predicate, Value: value, Confidence: 0.9, Origin: afibrain.OriginInferred}
}

// A new value for the same (subject, predicate) invalidates the old fact
// instead of deleting it: the history keeps both, the current read only the
// new one.
func TestAddFactSupersedesAndKeepsHistory(t *testing.T) {
	s := openTest(t)
	old, err := s.AddFact(memCtx, memScope, memInferred("@rhea", "role", "engineer"))
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.AddFact(memCtx, memScope, memInferred("@Rhea", "role", "AI governance lead"))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := s.CurrentFacts(memCtx, memScope, FactFilter{Subject: "@rhea"})
	if err != nil || len(cur) != 1 || cur[0].ID != next.ID || cur[0].Value != "AI governance lead" {
		t.Fatalf("current %+v, %v", cur, err)
	}
	hist, err := s.MemoryHistory(memCtx, memScope, "@rhea", "role")
	if err != nil || len(hist) != 2 {
		t.Fatalf("history %+v, %v", hist, err)
	}
	if hist[0].ID != old.ID || hist[0].InvalidAt == nil || hist[0].SupersededBy != next.ID {
		t.Fatalf("old fact not superseded in place: %+v", hist[0])
	}
	if !hist[1].Current() {
		t.Fatalf("new fact not current: %+v", hist[1])
	}
}

// Saying the same thing again reconfirms the fact: no new row.
func TestAddFactSameValueReconfirms(t *testing.T) {
	s := openTest(t)
	first, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	again, err := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	if err != nil || again.ID != first.ID {
		t.Fatalf("reconfirm made %+v, %v", again, err)
	}
	if hist, _ := s.MemoryHistory(memCtx, memScope, "@raj", "org"); len(hist) != 1 {
		t.Fatalf("history %d rows", len(hist))
	}
}

// A user-stated fact always wins a contradiction: an inferred one is refused
// and recorded nowhere.
func TestInferredFactCannotBeatUserFact(t *testing.T) {
	s := openTest(t)
	mine := MemoryInput{Subject: "you", Predicate: "home city", Value: "Toronto", Origin: afibrain.OriginUser}
	if _, err := s.AddFact(memCtx, memScope, mine); err != nil {
		t.Fatal(err)
	}
	_, err := s.AddFact(memCtx, memScope, memInferred("you", "home city", "Vancouver"))
	if !errors.Is(err, ErrUserFactWins) {
		t.Fatalf("inferred over user: %v", err)
	}
	hist, _ := s.MemoryHistory(memCtx, memScope, "you", "home city")
	if len(hist) != 1 || hist[0].Value != "Toronto" || !hist[0].Current() {
		t.Fatalf("history %+v", hist)
	}
	// The person can still change their own fact.
	if _, err := s.AddFact(memCtx, memScope, MemoryInput{Subject: "you", Predicate: "home city", Value: "Montreal", Origin: afibrain.OriginUser}); err != nil {
		t.Fatal(err)
	}
}

// Edit writes a new user fact that supersedes the old one; editing a fact that
// is no longer current is stale.
func TestEditFactWritesUserFact(t *testing.T) {
	s := openTest(t)
	f, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	edited, err := s.EditFact(memCtx, memScope, f.ID, "Globex")
	if err != nil || edited.Origin != afibrain.OriginUser || edited.Value != "Globex" || edited.Confidence != 1 {
		t.Fatalf("edited %+v, %v", edited, err)
	}
	if _, err := s.EditFact(memCtx, memScope, f.ID, "Initech"); !errors.Is(err, ErrStale) {
		t.Fatalf("edit of superseded fact: %v", err)
	}
	if _, err := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme")); !errors.Is(err, ErrUserFactWins) {
		t.Fatalf("inferred over edit: %v", err)
	}
}

// Forget is a hard delete of the whole chain plus a suppression: the same
// inference cannot re-teach it, and only the person can.
func TestForgetIsHardAndSuppressesRelearning(t *testing.T) {
	s := openTest(t)
	a, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "phone", "555-0100"))
	b, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "phone", "555-0199"))
	if err := s.ForgetFact(memCtx, memScope, b.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a.ID, b.ID} {
		if _, err := s.FactByID(memCtx, memScope, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("forgotten %s still readable: %v", id, err)
		}
	}
	if hist, _ := s.MemoryHistory(memCtx, memScope, "@raj", "phone"); len(hist) != 0 {
		t.Fatalf("history survived forget: %+v", hist)
	}
	if _, err := s.AddFact(memCtx, memScope, memInferred("@RAJ", "Phone", "555-0100")); !errors.Is(err, ErrSuppressed) {
		t.Fatalf("relearned a forgotten fact: %v", err)
	}
	if _, err := s.AddFact(memCtx, memScope, MemoryInput{Subject: "@raj", Predicate: "phone", Value: "555-0123", Origin: afibrain.OriginUser}); err != nil {
		t.Fatalf("the person could not re-teach it: %v", err)
	}
	if _, err := s.AddFact(memCtx, memScope, memInferred("@raj", "phone", "555-0100")); !errors.Is(err, ErrUserFactWins) {
		t.Fatalf("after the person re-taught it: %v", err)
	}
}

// Scope wall: another space's fact reads as not found and never lists.
func TestFactsStayInTheirScope(t *testing.T) {
	s := openTest(t)
	org := afibrain.OrgScope("acme")
	f, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	if _, err := s.FactByID(memCtx, org, f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-scope read: %v", err)
	}
	if _, err := s.EditFact(memCtx, org, f.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-scope edit: %v", err)
	}
	if err := s.ForgetFact(memCtx, org, f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-scope forget: %v", err)
	}
	if cur, _ := s.CurrentFacts(memCtx, org, FactFilter{}); len(cur) != 0 {
		t.Fatalf("org listed memScope facts: %+v", cur)
	}
	if err := s.Touch(memCtx, org, []string{f.ID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.FactByID(memCtx, memScope, f.ID)
	if !got.LastAccessAt.IsZero() {
		t.Fatalf("cross-scope touch landed: %+v", got)
	}
	if _, err := s.AddFact(memCtx, afibrain.Scope("nope"), memInferred("a", "b", "c")); !errors.Is(err, afibrain.ErrScopeWall) {
		t.Fatalf("invalid scope: %v", err)
	}
}

// Touch records when a fact was last retrieved.
func TestTouchRecordsAccess(t *testing.T) {
	s := openTest(t)
	f, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := s.Touch(memCtx, memScope, []string{f.ID}, at); err != nil {
		t.Fatal(err)
	}
	got, _ := s.FactByID(memCtx, memScope, f.ID)
	if !got.LastAccessAt.Equal(at) {
		t.Fatalf("last access %v", got.LastAccessAt)
	}
}

// Topic slot facts share the table and are not semantic memory.
func TestCurrentFactsSkipTopicSlots(t *testing.T) {
	s := openTest(t)
	if _, err := s.db.ExecContext(memCtx, `INSERT INTO facts (id, scope, topic_id, slot, subject, predicate, value, recorded_at, origin) VALUES ('slot1', ?, 't1', 'return', '@raj', 'org', 'x', 1, 'inferred')`, string(memScope)); err != nil {
		t.Fatal(err)
	}
	f, err := s.AddFact(memCtx, memScope, memInferred("@raj", "org", "Acme"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := s.CurrentFacts(memCtx, memScope, FactFilter{})
	if len(cur) != 1 || cur[0].ID != f.ID {
		t.Fatalf("current %+v", cur)
	}
	if _, err := s.FactByID(memCtx, memScope, "slot1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("slot fact read as semantic: %v", err)
	}
}

// Forget also removes an older value that was retired rather than superseded
// (no link to the current row).
func TestForgetRemovesRetiredValues(t *testing.T) {
	s := openTest(t)
	old, _ := s.AddFact(memCtx, memScope, memInferred("@raj", "phone", "555-0100"))
	if err := s.RetireFact(memCtx, memScope, old.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	cur, err := s.AddFact(memCtx, memScope, memInferred("@raj", "phone", "555-0199"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetFact(memCtx, memScope, cur.ID); err != nil {
		t.Fatal(err)
	}
	if hist, _ := s.MemoryHistory(memCtx, memScope, "@raj", "phone"); len(hist) != 0 {
		t.Fatalf("forget left %+v", hist)
	}
}
