package phoneaside

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func TestPhoneAsideFreezesEvidenceAndBindsQuoteToCaller(t *testing.T) {
	now := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	anchor := Anchor{ID: "chat/ask", Revision: strings.Repeat("1", 32)}
	ref := phonefeed.Ref{Kind: "entry", ID: "entry-1"}
	facts := []Fact{{Ref: ref, Text: "original finding"}}
	evidence := Capture(anchor, ref, "Can this proceed?", facts)
	var quotes Quotes
	quote, err := quotes.Issue(t.Context(), "first", Ask{Anchor: anchor, Question: "What led here?"}, evidence, now, nil)
	if err != nil || quote.USD != 0 {
		t.Fatalf("quote: %+v, %v", quote, err)
	}
	commit := Commit{Token: quote.Token, Key: "receipt"}
	if _, err := quotes.Run(t.Context(), "second", commit, now, nil); err != ErrQuote {
		t.Fatalf("another caller used the quote: %v", err)
	}
	facts[0].Text = "later finding"
	thread, err := quotes.Run(t.Context(), "first", commit, now, nil)
	if err != nil || !strings.Contains(thread.Answer, "original finding") ||
		thread.Snapshot != evidence.Snapshot || !thread.Expires.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("thread: %+v, %v", thread, err)
	}
	if _, err := quotes.Run(context.Background(), "first", commit, now, nil); err != ErrQuote {
		t.Fatalf("a consumed quote ran again: %v", err)
	}
}
