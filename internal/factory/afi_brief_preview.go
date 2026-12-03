package factory

import "time"

// ── A SAMPLE BRIEF, PRICED BEFORE IT IS WRITTEN ─────────────────────────────
//
// A brief preview is a real model call on the person's recorded task facts,
// written in a chosen tone and length so they can hear it before they commit
// a schedule to it. It is never free and never a surprise: the engine first
// answers a quote (model, price ceiling, expiry) and spends nothing; only a
// second call that names that exact quote, unexpired, at a price no higher,
// writes the sample. The sample is kept as the person's last preview, apart
// from the day's real briefs.

// AfiBriefStyle is a brief's voice: tone "", "direct" or "warm"; length "",
// "short", "standard" or "detailed" (the afi.preferences values).
type AfiBriefStyle struct {
	Tone        string `json:"tone"`
	BriefLength string `json:"brief_length"`
}

// Valid reports whether s uses the afi.preferences values.
func (s AfiBriefStyle) Valid() bool {
	switch s.Tone {
	case "", "direct", "warm":
	default:
		return false
	}
	switch s.BriefLength {
	case "", "short", "standard", "detailed":
		return true
	}
	return false
}

// AfiBriefPreviewRequest asks for a preview quote (QuoteID empty) or the
// preview that quote priced.
type AfiBriefPreviewRequest struct {
	Space    string `json:"space"`
	Timezone string `json:"timezone"`
	AfiBriefStyle
	QuoteID string `json:"quote_id,omitempty"`
}

// AfiBriefPreviewQuote is a preview's price, answered before any spend.
// PriceUSD is the most the one call may cost.
type AfiBriefPreviewQuote struct {
	ID       string `json:"quote_id"`
	Space    string `json:"space"`
	Timezone string `json:"timezone"`
	AfiBriefStyle
	Model     string    `json:"model"`
	PriceUSD  float64   `json:"price_usd"`
	ExpiresAt time.Time `json:"expires_at"`
	Ledger    string    `json:"ledger"`
}

// AfiBriefPreview is the sample written under an approved quote. Sample is
// always true: it is not a day's brief and is not kept in afi.today.
type AfiBriefPreview struct {
	Sample bool      `json:"sample"`
	At     time.Time `json:"at"`
	AfiBriefStyle
	Paragraphs []string       `json:"paragraphs"`
	References []AfiReference `json:"references"`
	Model      string         `json:"model"`
	QuoteID    string         `json:"quote_id"`
	SpendUSD   float64        `json:"spend_usd"`
}
