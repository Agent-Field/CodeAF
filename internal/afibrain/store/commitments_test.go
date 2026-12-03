package store

import (
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
)

func memDay(d int) *time.Time {
	t := time.Date(2026, 12, d, 17, 0, 0, 0, time.UTC)
	return &t
}

// The same open promise said twice is one row whose due date moves.
func TestAddCommitmentDedupesOpenPromise(t *testing.T) {
	s := openTest(t)
	first, err := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "Send the pricing spec.", DueAt: memDay(5)})
	if err != nil || first.Status != CommitmentOpen || first.Rev != 1 {
		t.Fatalf("added %+v, %v", first, err)
	}
	again, err := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "Me", To: "@Raj", What: "send  the pricing spec", DueAt: memDay(6)})
	if err != nil || again.ID != first.ID || !again.DueAt.Equal(*memDay(6)) || again.Rev != 2 {
		t.Fatalf("dedupe made %+v, %v", again, err)
	}
	open, _ := s.OpenCommitments(memCtx, memScope, CommitmentFilter{})
	if len(open) != 1 {
		t.Fatalf("open %d", len(open))
	}
	other, _ := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "@raj", To: "me", What: "Send the pricing spec", DueAt: memDay(6)})
	if other.ID == first.ID {
		t.Fatal("a promise the other way was merged")
	}
	if mine, _ := s.OpenCommitments(memCtx, memScope, CommitmentFilter{By: "me"}); len(mine) != 1 || mine[0].ID != first.ID {
		t.Fatalf("by me %+v", mine)
	}
	if theirs, _ := s.OpenCommitments(memCtx, memScope, CommitmentFilter{To: "ME"}); len(theirs) != 1 || theirs[0].ID != other.ID {
		t.Fatalf("to me %+v", theirs)
	}
}

// Closing a commitment takes the revision last read; a stale one is refused.
// A closed promise said again is a new row.
func TestUpdateCommitmentNeedsRevision(t *testing.T) {
	s := openTest(t)
	c, _ := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "spec", DueAt: memDay(5)})
	done, err := s.UpdateCommitment(memCtx, memScope, c.ID, c.Rev, CommitmentPatch{Status: CommitmentDone})
	if err != nil || done.Status != CommitmentDone || done.Rev != c.Rev+1 {
		t.Fatalf("done %+v, %v", done, err)
	}
	if _, err := s.UpdateCommitment(memCtx, memScope, c.ID, c.Rev, CommitmentPatch{Status: CommitmentReleased}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale update: %v", err)
	}
	if _, err := s.UpdateCommitment(memCtx, memScope, c.ID, done.Rev, CommitmentPatch{Status: "maybe"}); err == nil {
		t.Fatal("unknown status accepted")
	}
	again, _ := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "spec", DueAt: memDay(9)})
	if again.ID == c.ID {
		t.Fatal("a done promise was reopened")
	}
}

// DueBetween lists open promises due in [from, to).
func TestDueBetween(t *testing.T) {
	s := openTest(t)
	a, _ := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "a", DueAt: memDay(3)})
	_, _ = s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "b", DueAt: memDay(4)})
	_, _ = s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "no date"})
	from := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	due, err := s.DueBetween(memCtx, memScope, from, from.Add(24*time.Hour))
	if err != nil || len(due) != 1 || due[0].ID != a.ID {
		t.Fatalf("due %+v, %v", due, err)
	}
}

// Scope wall for commitments.
func TestCommitmentsStayInTheirScope(t *testing.T) {
	s := openTest(t)
	org := afibrain.OrgScope("acme")
	c, _ := s.AddCommitment(memCtx, memScope, CommitmentInput{By: "me", To: "@raj", What: "spec", DueAt: memDay(5)})
	if _, err := s.UpdateCommitment(memCtx, org, c.ID, c.Rev, CommitmentPatch{Status: CommitmentDone}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-scope update: %v", err)
	}
	if open, _ := s.OpenCommitments(memCtx, org, CommitmentFilter{}); len(open) != 0 {
		t.Fatalf("org saw personal: %+v", open)
	}
	if _, err := s.AddCommitment(memCtx, afibrain.Scope(""), CommitmentInput{By: "me", To: "x", What: "y"}); !errors.Is(err, afibrain.ErrScopeWall) {
		t.Fatalf("invalid scope: %v", err)
	}
}
