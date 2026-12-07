package store

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// A WOULD-HAVE-PINGED ROW KEEPS ONLY THE DAY, THE THREAD AND THE TIME, and
// another scope never counts it.
func TestWouldPingsCountByDayInScope(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	for _, id := range []string{"tp_a", "tp_b"} {
		if err := s.RecordWouldPing(WithAt(ctx, at), ab.ScopePersonal, "2026-12-02", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordWouldPing(ctx, ab.ScopePersonal, "2026-12-03", "tp_a"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.WouldPingsOn(ctx, ab.ScopePersonal, "2026-12-02"); err != nil || n != 2 {
		t.Fatalf("would pings %d %v, want 2", n, err)
	}
	if n, err := s.WouldPingsOn(ctx, ab.OrgScope("acme"), "2026-12-02"); err != nil || n != 0 {
		t.Fatalf("another scope counted %d %v", n, err)
	}
	if err := s.RecordWouldPing(ctx, ab.Scope(""), "2026-12-02", "tp_a"); err == nil {
		t.Fatal("an invalid scope wrote a row")
	}
}
