package store

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// MailWithDomain finds earlier mail that names a domain, in the scope only.
func TestMailWithDomainIsEarlierMailInTheScope(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	at := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	add := func(scope ab.Scope, id string, when time.Time, actors ...string) {
		t.Helper()
		sig := mailSignal(id, "1")
		sig.Scope, sig.OccurredAt, sig.Actors = scope, when, actors
		if _, _, err := s.InsertSignal(ctx, sig); err != nil {
			t.Fatal(err)
		}
	}
	add(ab.ScopePersonal, "receipt", at, "Northwind <billing@northwind.example>")
	add(ab.ScopePersonal, "reply", at.Add(time.Hour), "me@example.test", "rhea@northwind.example")
	add(ab.ScopePersonal, "lookalike", at, "x@notnorthwind.example")
	add(ab.ScopePersonal, "later", at.Add(48*time.Hour), "billing@northwind.example")
	add(ab.Scope("org:other"), "other-scope", at, "billing@northwind.example")

	got, err := s.MailWithDomain(ctx, ab.ScopePersonal, "Northwind.example", at.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, sig := range got {
		ids = append(ids, sig.ExternalID)
	}
	if len(ids) != 2 || ids[0] != "receipt" || ids[1] != "reply" {
		t.Fatalf("mail with northwind.example = %v, want [receipt reply]", ids)
	}
	if none, err := s.MailWithDomain(ctx, ab.Scope("org:nobody"), "northwind.example", at.Add(24*time.Hour)); err != nil || len(none) != 0 {
		t.Fatalf("another scope sees %d signals (%v)", len(none), err)
	}
}
