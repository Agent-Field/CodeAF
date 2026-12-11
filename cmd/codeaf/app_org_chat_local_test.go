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
	release := holdTurnQuote(q, nil, nil)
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

// What a quoted runner chat turn spends is posted as it settles: each new
// amount once, under its own key, and nothing when nothing more was spent.
func TestARunnerChatTurnPostsWhatItSpends(t *testing.T) {
	type post struct {
		usd float64
		key string
	}
	var posts []post
	p := &orgSpendPoster{key: "tok", post: func(usd float64, key string) { posts = append(posts, post{usd, key}) }}
	_ = p.save(0.01, nil)
	_ = p.save(0.01, nil)
	_ = p.save(0.03, nil)
	if len(posts) != 2 || posts[0].key != "tok-1" || posts[1].key != "tok-2" ||
		posts[0].usd < 0.0099 || posts[0].usd > 0.0101 || posts[1].usd < 0.0199 || posts[1].usd > 0.0201 {
		t.Fatalf("posts = %+v", posts)
	}
}
