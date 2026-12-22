package session

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestQuotedFollowUpKeepsSpentBudgetWithoutCancelledTurn(t *testing.T) {
	q := &provider.QuoteBudget{ID: "approved", USD: 0.04}
	ctx, cancel := context.WithCancel(provider.WithQuoteBudget(context.Background(), q))
	cancel()
	next := followUpContext(ctx)
	if next.Err() != nil || provider.QuoteBudgetFrom(next) != q {
		t.Fatal("a late steering message must remain inside the original turn ceiling")
	}
	if followUpContext(context.Background()) != context.Background() {
		t.Fatal("ordinary chats keep their usual independent turn")
	}
}
