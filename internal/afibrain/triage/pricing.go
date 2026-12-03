package triage

import (
	"context"
	"errors"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Model is the flash model triage runs on.
const Model = "deepseek/deepseek-v4.1-flash"

// OpenRouter list price for Model, USD per million tokens (2 Dec 2026).
const (
	PricePerMInput  = 0.051
	PricePerMOutput = 0.48
)

// MaxOutputTokens bounds one triage answer.
const MaxOutputTokens = 600

// ErrOverBudget refuses a triage call the brain's budget cannot cover. The
// caller degrades to rules-only.
var ErrOverBudget = errors.New("afibrain: the brain's model budget is spent for today; using rules only")

// Budget prices model spend before it runs. Reserve holds usd against the
// scope's daily cap or refuses; release settles the hold at the actual cost.
type Budget interface {
	Reserve(ctx context.Context, scope ab.Scope, usd float64) (release func(actual float64), err error)
}

// Estimate is the most a call can cost at list price: every prompt token
// in, and the whole output allowance out.
func Estimate(inTokens, maxOut int) float64 {
	return float64(inTokens)*PricePerMInput/1e6 + float64(maxOut)*PricePerMOutput/1e6
}

// PromptBound is an upper bound on a request's prompt tokens: its bytes
// (a token is at least one byte) plus framing, the same way the provider's
// quote check counts them.
func PromptBound(req StructuredRequest) int {
	return 64 + 2*16 + len(req.System) + len(req.User) + len(req.Schema) + len(req.SchemaName) + 64
}
