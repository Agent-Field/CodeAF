package store

import (
	"context"
	"errors"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// A newer version is found only in the signal's own scope.
func TestNewerVersionStaysInItsScope(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	sig := func(scope ab.Scope, v string) ab.Signal {
		return ab.Signal{Source: ab.SourceCalendar, ExternalID: "ev-board", Version: v, Scope: scope, OccurredAt: *now, ReceivedAt: *now}
	}
	if _, _, err := s.InsertSignal(ctx, sig(ab.ScopePersonal, "3")); err != nil {
		t.Fatal(err)
	}
	got, err := s.NewerVersion(ctx, ab.ScopePersonal, sig(ab.ScopePersonal, "2"))
	if err != nil || got.Version != "3" {
		t.Fatalf("newer version = %+v %v, want v3", got, err)
	}
	if _, err := s.NewerVersion(ctx, ab.ScopePersonal, sig(ab.ScopePersonal, "10")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("v10 after v3: %v, want ErrNotFound (numeric order)", err)
	}
	if _, err := s.NewerVersion(ctx, ab.OrgScope("acme"), sig(ab.OrgScope("acme"), "2")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another scope saw the newer version: %v", err)
	}
}

// A thread's recorded triage is read only in its own scope.
func TestThreadTriagesStayInTheirScope(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	got, _, err := s.InsertSignal(ctx, ab.Signal{Source: ab.SourceGmail, ExternalID: "m-1", Version: "1", Scope: ab.ScopePersonal,
		OccurredAt: *now, ReceivedAt: *now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSignalTriage(ctx, ab.ScopePersonal, got.ID, []byte(`{"Topic":{"Channel":"travel"}}`), tp.ID); err != nil {
		t.Fatal(err)
	}
	if raws, err := s.ThreadTriages(ctx, ab.ScopePersonal, tp.ID); err != nil || len(raws) != 1 {
		t.Fatalf("own scope: %d triages %v", len(raws), err)
	}
	if raws, err := s.ThreadTriages(ctx, ab.OrgScope("acme"), tp.ID); err != nil || len(raws) != 0 {
		t.Fatalf("another scope read %d triages %v", len(raws), err)
	}
	if _, at, ok, err := s.LatestThreadTriage(ctx, ab.ScopePersonal, tp.ID); err != nil || !ok || !at.Equal(*now) {
		t.Fatalf("own scope: latest received %v, ok %v, %v", at, ok, err)
	}
	if raw, _, ok, err := s.LatestThreadTriage(ctx, ab.OrgScope("acme"), tp.ID); err != nil || ok || raw != nil {
		t.Fatalf("another scope read the latest triage %s (ok %v) %v", raw, ok, err)
	}
}
