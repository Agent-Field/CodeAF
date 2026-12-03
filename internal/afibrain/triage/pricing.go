package triage

import (
	"context"
	"errors"
	"math"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Rates is what a triage call costs where it is sent: the model and its
// published prices. Whoever routes the call supplies them (the host's model
// route, or a replay's configuration); the build names no model and no price.
type Rates struct {
	// Model is the model the call goes to.
	Model string
	// InPerM and OutPerM are USD per million prompt and completion tokens.
	InPerM, OutPerM float64
	// PerCall is a flat USD fee per request, when the route charges one.
	PerCall float64

	recorded bool
}

// RecordedModel is the model a replayed answer reports when its recording
// names none.
const RecordedModel = "recorded"

// Recorded is the price of answers replayed from a recording that holds no
// price: no model is called, so nothing is spent.
func Recorded() Rates { return Rates{Model: RecordedModel, recorded: true} }

// ErrUnpriced refuses a triage call whose price is not known. The call is not
// made; the caller degrades to rules-only, as it does over budget.
var ErrUnpriced = errors.New("afibrain: the triage model has no known price; the call is not made")

// Known reports whether r prices a call: a recording, or a named model with
// a positive output price and non-negative input and per-call prices.
func (r Rates) Known() bool {
	if r.recorded {
		return true
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	return strings.TrimSpace(r.Model) != "" &&
		finite(r.InPerM) && r.InPerM >= 0 &&
		finite(r.OutPerM) && r.OutPerM > 0 &&
		finite(r.PerCall) && r.PerCall >= 0
}

// Estimate is the most a call can cost at r: every prompt token in, and the
// whole output allowance out. An unknown price refuses with ErrUnpriced; it
// is never estimated as free.
func (r Rates) Estimate(inTokens, maxOut int) (float64, error) {
	if !r.Known() {
		return 0, ErrUnpriced
	}
	return r.Cost(inTokens, maxOut), nil
}

// Cost prices tokens at r.
func (r Rates) Cost(inTokens, outTokens int) float64 {
	return float64(inTokens)*r.InPerM/1e6 + float64(outTokens)*r.OutPerM/1e6 + r.PerCall
}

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

// PromptBound is an upper bound on a request's prompt tokens: its bytes
// (a token is at least one byte) plus framing, the same way the provider's
// quote check counts them.
func PromptBound(req StructuredRequest) int {
	return 64 + 2*16 + len(req.System) + len(req.User) + len(req.Schema) + len(req.SchemaName) + 64
}
