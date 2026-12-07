package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A preview is written only under the exact quote the person approved.
func TestAPreviewNeedsItsExactUnexpiredQuote(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	style := factory.AfiBriefStyle{Tone: "warm", BriefLength: "short"}
	approval := store.AfiPreviewApproval{Quote: factory.AfiBriefPreviewQuote{ID: "q1", Space: "org", Timezone: "Europe/London",
		AfiBriefStyle: style, Model: "m", PriceUSD: 0.01, ExpiresAt: now.Add(time.Minute)}}
	body := factory.AfiBriefPreviewRequest{Space: "org", Timezone: "Europe/London", AfiBriefStyle: style, QuoteID: "q1"}
	if !afiPreviewMatches(approval, true, body, now, "m") {
		t.Fatal("the exact quote must be accepted")
	}
	other := body
	other.Tone = "direct"
	for name, ok := range map[string]bool{
		"missing":       afiPreviewMatches(approval, false, body, now, "m"),
		"another style": afiPreviewMatches(approval, true, other, now, "m"),
		"expired":       afiPreviewMatches(approval, true, body, now.Add(time.Hour), "m"),
		"model moved":   afiPreviewMatches(approval, true, body, now, "m2"),
	} {
		if ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAfiSpentSinceCountsTheLastDay(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	debits := []store.AfiDebit{{At: now.Add(-25 * time.Hour), USD: 5}, {At: now.Add(-time.Hour), USD: 0.25}, {At: now, USD: 0.5}}
	if got := afiSpentSince(debits, now.Add(-24*time.Hour)); got != 0.75 {
		t.Errorf("spent = %v", got)
	}
}
