package knowledge

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/provider"
)

var ErrRecallQuoteLimit = errors.New("too many pending Library estimates")
var ErrRecallQuotePrice = errors.New("the Library model has no valid price")

// RecallQuotes keeps short-lived, one-use approvals. The quote only stores a
// digest of the requested content and provider credential.
type RecallQuotes struct {
	mu     sync.Mutex
	issued map[string]RecallQuote
}

type RecallQuote struct {
	Estimate     RecallEstimate
	viewer       string
	input, route [32]byte
	rates        catalog.TextRates
}

func (b *RecallQuotes) Issue(viewer string, now time.Time, cfg provider.Config, rates catalog.TextRates, input []byte) (RecallEstimate, error) {
	if cfg.Direct || cfg.BaseURL != "https://openrouter.ai/api/v1" || rates.Request != 0 {
		return RecallEstimate{}, provider.ErrQuoteUnsupported
	}
	for _, rate := range []float64{rates.Input, rates.Output, rates.Request} {
		if rate < 0 || math.IsInf(rate, 0) || math.IsNaN(rate) {
			return RecallEstimate{}, ErrRecallQuotePrice
		}
	}
	usd := RecallPrice(input, rates)
	if math.IsInf(usd, 0) || math.IsNaN(usd) {
		return RecallEstimate{}, ErrRecallQuotePrice
	}
	estimate := RecallEstimate{Quote: rand.Text(), Model: cfg.Model, USD: usd, ExpiresAt: now.Add(2 * time.Minute)}
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, q := range b.issued {
		if !now.Before(q.Estimate.ExpiresAt) {
			delete(b.issued, id)
		}
	}
	if len(b.issued) >= 64 {
		return RecallEstimate{}, ErrRecallQuoteLimit
	}
	if b.issued == nil {
		b.issued = make(map[string]RecallQuote)
	}
	b.issued[estimate.Quote] = RecallQuote{estimate, viewer, sha256.Sum256(input), recallRouteDigest(cfg), rates}
	return estimate, nil
}

// Take does not spend a different viewer's quote, and consumes the caller's
// quote before any provider work. An uncertain reply cannot be replayed.
func (b *RecallQuotes) Take(id, viewer string, now time.Time) (RecallQuote, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q, ok := b.issued[id]
	if !ok || q.viewer != viewer {
		return RecallQuote{}, false
	}
	delete(b.issued, id)
	return q, now.Before(q.Estimate.ExpiresAt)
}

func (q RecallQuote) Budget(rates catalog.TextRates) *provider.QuoteBudget {
	return &provider.QuoteBudget{ID: q.Estimate.Quote, Model: q.Estimate.Model, USD: q.Estimate.USD, StrictLimit: true,
		PromptPerMillion: rates.Input * 1e6, CompletionPerMillion: rates.Output * 1e6}
}

func (q RecallQuote) ForInput(input []byte) bool {
	return q.input == sha256.Sum256(input)
}

func (q RecallQuote) ForRoute(cfg provider.Config, rates catalog.TextRates) bool {
	return q.route == recallRouteDigest(cfg) && rates.Input >= 0 && rates.Input <= q.rates.Input &&
		rates.Output >= 0 && rates.Output <= q.rates.Output && rates.Request >= 0 && rates.Request <= q.rates.Request
}

func recallRouteDigest(cfg provider.Config) [32]byte {
	return sha256.Sum256([]byte(cfg.SourceID + "\x00" + cfg.BaseURL + "\x00" + cfg.Model + "\x00" + cfg.APIKey))
}
