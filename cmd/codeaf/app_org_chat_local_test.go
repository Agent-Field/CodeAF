package main

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// A runner chat's later turn is held to its estimate: the quote kept for its
// client id binds that one submit, once (a retry with it is refused), and every other submit is untouched.
func TestARunnerChatTurnIsHeldToItsQuoteOnce(t *testing.T) {
	q := &provider.QuoteBudget{ID: "tok", Model: "m", USD: 0.01}
	release := holdTurnQuote(q)
	defer release()
	supply := appTurnQuoteContext(nil)
	ctx, err := supply(context.Background(), "other")
	if err != nil || provider.QuoteBudgetFrom(ctx) != nil {
		t.Fatalf("another submit was bound: %v", err)
	}
	ctx, err = supply(context.Background(), "tok")
	if err != nil || provider.QuoteBudgetFrom(ctx) != q {
		t.Fatalf("the quoted submit was not bound: %v", err)
	}
	if _, err := supply(context.Background(), "tok"); err == nil {
		t.Fatal("a used quote's client id was let through again")
	}
}
