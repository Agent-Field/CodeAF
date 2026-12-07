package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestRunRowsStayInTheirScope(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	org := ab.OrgScope("acme")
	at := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	if err := s.ReserveSpend(ctx, ab.ScopePersonal, "2026-11-23", 0.1, 0.25); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.TakePing(ctx, ab.ScopePersonal, "2026-11-23", 3); err != nil || !ok {
		t.Fatalf("take ping: %v %v", ok, err)
	}
	if err := s.AddProposal(ctx, ChannelProposal{Scope: ab.ScopePersonal, Name: "money", ThreadIDs: []string{"tp_1"}}); err != nil {
		t.Fatal(err)
	}
	if _, claimed, err := s.ClaimBackfill(ctx, ab.ScopePersonal, ab.SourceGmail, at); err != nil || !claimed {
		t.Fatalf("claim: %v %v", claimed, err)
	}

	if v, err := s.SpendOn(ctx, org, "2026-11-23"); err != nil || v != 0 {
		t.Fatalf("org spend = %v %v", v, err)
	}
	if n, err := s.PingsOn(ctx, org, "2026-11-23"); err != nil || n != 0 {
		t.Fatalf("org pings = %v %v", n, err)
	}
	if ps, err := s.Proposals(ctx, org); err != nil || len(ps) != 0 {
		t.Fatalf("org proposals = %v %v", ps, err)
	}
	if err := s.SettleProposal(ctx, org, "money", ProposalDeclined); !errors.Is(err, ErrNotFound) {
		t.Fatalf("settling another scope's proposal: %v", err)
	}
	if _, err := s.GetBackfill(ctx, org, ab.SourceGmail); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another scope's backfill: %v", err)
	}
	if _, claimed, err := s.ClaimBackfill(ctx, ab.ScopePersonal, ab.SourceGmail, at.Add(time.Hour)); err != nil || claimed {
		t.Fatalf("second claim: %v %v, want refused", claimed, err)
	}
	if _, err := s.UntriagedSignals(ctx, ab.Scope("nobody"), "", time.Time{}, 0); !errors.Is(err, ab.ErrScopeWall) {
		t.Fatalf("invalid scope: %v", err)
	}
	if err := s.SettleProposal(ctx, ab.ScopePersonal, "money", ProposalDeclined); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleProposal(ctx, ab.ScopePersonal, "money", ProposalAccepted); !errors.Is(err, ErrStale) {
		t.Fatalf("settling twice: %v", err)
	}
	if err := s.AddProposal(ctx, ChannelProposal{Scope: ab.ScopePersonal, Name: "money"}); !errors.Is(err, ErrProposed) {
		t.Fatalf("proposing a name twice: %v", err)
	}
}
