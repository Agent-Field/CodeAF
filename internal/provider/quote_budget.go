package provider

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/guard"
)

const QuoteOverrunMargin = 0.25

var (
	ErrQuotePrompt      = errors.New("prompt costs more than the approved quote")
	ErrQuoteOverrun     = errors.New("provider charge exceeded the approved quote plus 25%; approve a fresh quote")
	ErrQuoteUnsupported = errors.New("this provider request has no enforceable quote ceiling")
	ErrQuoteUnconfirmed = errors.New("provider charge could not be confirmed; approve a fresh quote")
)

func IsQuoteRefusal(err error) bool {
	return errors.Is(err, ErrQuotePrompt) || errors.Is(err, ErrQuoteOverrun) ||
		errors.Is(err, ErrQuoteUnconfirmed) || errors.Is(err, ErrQuoteUnsupported)
}

type QuoteOverrun struct {
	QuoteID     string  `json:"quote_id"`
	Model       string  `json:"model"`
	ApprovedUSD float64 `json:"approved_usd"`
	CeilingUSD  float64 `json:"ceiling_usd"`
	ActualUSD   float64 `json:"actual_usd"`
}

func (e *QuoteOverrun) Error() string { return ErrQuoteOverrun.Error() }
func (e *QuoteOverrun) Unwrap() error { return ErrQuoteOverrun }

// QuoteBudget belongs to one approved quote. Callers with durable quotes
// persist overruns and restore the hold before reusing the quote on restart.
type QuoteBudget struct {
	ID                   string
	Model                string
	USD                  float64
	PromptPerMillion     float64
	CompletionPerMillion float64
	StrictLimit          bool
	RecordOverrun        func(context.Context, QuoteOverrun) error
	// Shared jobs serialize all stages and restore their settled spend before the next send.
	ScopeLock      *sync.Mutex
	LoadSpend      func() (float64, error)
	SaveSpend      func(spent float64, hold error) error
	UseClientRates bool

	mu    sync.Mutex
	spent float64
	held  error
}

func finiteNonnegative(n float64) bool {
	return n >= 0 && !math.IsInf(n, 0)
}

// QuotedPromptTokenBound uses a UTF-8 byte upper bound for plain text plus
// framing allowances. Reject content whose provider cost is not token-priced.
func QuotedPromptTokenBound(messages []ai.Message) (int, error) {
	count := 64
	for _, m := range messages {
		switch m.Role {
		case "system", "user", "assistant", "tool":
		default:
			return 0, ErrQuoteUnsupported
		}
		count += len(m.ToolCallID)
		for _, call := range m.ToolCalls {
			count += 32 + len(call.ID) + len(call.Type) + len(call.Function.Name) + len(call.Function.Arguments)
		}
		count += 16
		for _, p := range m.Content {
			if p.Type != "text" || p.ImageURL != nil || p.VideoURL != nil || p.InputAudio != nil || p.InputFile != nil {
				return 0, ErrQuoteUnsupported
			}
			count += len(p.Text)
		}
	}
	return count, nil
}

func (c *Client) CompleteWithinQuote(ctx context.Context, q *QuoteBudget, messages []ai.Message, maxOutput int, options ...ai.Option) (*ai.Response, error) {
	request, err := c.newRequest(messages, append(options, ai.WithMaxTokens(maxOutput)))
	if err != nil {
		return nil, err
	}
	return c.completeBudgetedRequest(ctx, q, request)
}

func (c *Client) completeBudgetedRequest(ctx context.Context, q *QuoteBudget, request *ai.Request) (*ai.Response, error) {
	model := c.modelFor(request)
	if c.config.Direct || (c.config.BaseURL != catalog.DefaultBaseURL && !c.factoryQuoteDoor(ctx)) || q == nil || q.ID == "" || model == "" ||
		(q.Model != model && (!q.UseClientRates || q.Model != "")) ||
		!finiteNonnegative(q.USD) || !finiteNonnegative(q.USD*(1+QuoteOverrunMargin)) {
		return nil, ErrQuoteUnsupported
	}
	promptRate, completionRate := q.PromptPerMillion, q.CompletionPerMillion
	if !finiteNonnegative(promptRate) || !finiteNonnegative(completionRate) {
		return nil, ErrQuoteUnsupported
	}
	count, err := QuotedPromptTokenBound(request.Messages)
	if err != nil {
		return nil, err
	}
	for _, reasoning := range MessageReasoningFrom(ctx) {
		count += len(reasoning.Text) + len(reasoning.Details)
		if len(reasoning.Text)+len(reasoning.Details) > 0 {
			count += 32
		}
	}
	if len(request.Tools) > 0 {
		tools, err := json.Marshal(request.Tools)
		if err != nil {
			return nil, err
		}
		count += len(tools)
	}
	if request.ResponseFormat != nil {
		format, err := json.Marshal(request.ResponseFormat)
		if err != nil {
			return nil, err
		}
		count += len(format)
	}
	maxOutput := 2048
	if request.MaxTokens != nil {
		maxOutput = *request.MaxTokens
	}
	if q.ScopeLock != nil {
		q.ScopeLock.Lock()
		defer q.ScopeLock.Unlock()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.LoadSpend != nil {
		spent, err := q.LoadSpend()
		if err != nil {
			return nil, err
		}
		if !finiteNonnegative(spent) {
			return nil, ErrQuoteUnconfirmed
		}
		q.spent = max(q.spent, spent)
	}
	if q.held != nil {
		return nil, q.held
	}
	if float64(count)*promptRate/1e6 > q.USD-q.spent {
		return nil, ErrQuotePrompt
	}
	prices, err := c.quotedEndpointRates(ctx, request, model)
	if err != nil {
		return nil, errors.Join(ErrQuoteUnsupported, err)
	}
	if q.UseClientRates {
		promptRate, completionRate = prices.Prompt*1e6, prices.Output*1e6
	}
	inputRate := max(promptRate/1e6, prices.Input)
	input := float64(count) * inputRate
	if input > q.USD-q.spent {
		return nil, ErrQuotePrompt
	}
	ceiling := q.USD * (1 + QuoteOverrunMargin)
	dispatchCeiling := ceiling
	if q.StrictLimit {
		dispatchCeiling = q.USD
	}
	if completionRate > 0 {
		affordable := (dispatchCeiling - q.spent - input) * 1e6 / completionRate
		if affordable < float64(maxOutput) {
			maxOutput = int(math.Floor(affordable))
		}
	}
	if maxOutput < 1 {
		return nil, ErrQuotePrompt
	}
	request.MaxTokens = &maxOutput
	if c.config.BaseURL != catalog.DefaultBaseURL {
		// The door looks up the approval and remaining balance by job and ID.
		ctx = context.WithValue(ctx, factoryQuoteIDKey{}, q.ID)
	}
	// Quoted calls do not request affinity or a cache key. The published
	// input bound covers providers that cache automatically.
	ctx = context.WithValue(WithQuoteBudget(ctx, q), cacheKeyContextKey{}, "")
	if existing := reconcileFrom(ctx); existing != nil {
		ctx = WithReconcile(ctx, func(receipt Reconciled) {
			existing(receipt)
			if receipt.Found && !receipt.PriceMissing && finiteNonnegative(receipt.Cost) {
				// A receipt can be delivered synchronously by the transport.
				// The quote lock is still owned by the original request then.
				guard.Go("quoted model receipt", func() {
					q.reconcileCharge(context.WithoutCancel(ctx), model, receipt.Cost)
				})
			}
		})
	}
	reserved := false
	if reserve := QuoteReservationFrom(ctx); reserve != nil {
		amount := input + float64(maxOutput)*completionRate/1e6
		ctx = WithRequestAttemptCheck(ctx, func(ctx context.Context) error {
			err := reserve(ctx, amount)
			reserved = err == nil
			return err
		})
	}
	attempted := false
	reply, err := c.completeQuotedRequest(ctx, request, promptRate, completionRate, &attempted)
	if !attempted {
		if reserved && q.SaveSpend != nil {
			err = errors.Join(err, q.SaveSpend(q.spent, nil))
		}
		return reply, err
	}
	var usage *ai.Usage
	if reply != nil {
		usage = reply.Usage
	}
	return reply, q.settle(ctx, model, usage, err)
}

func (c *Client) quotedEndpointRates(ctx context.Context, request *ai.Request, model string) (catalog.TextRates, error) {
	key := request.APIKeyOverride
	if key == "" {
		var err error
		key, err = c.apiKeyNow()
		if err != nil {
			return catalog.TextRates{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client := c.http
	if c.config.BaseURL != catalog.DefaultBaseURL {
		checked := *client
		checked.Transport = factoryQuoteTransport{client.Transport}
		client = &checked
	}
	return catalog.TextEndpointRates(ctx, catalog.Options{BaseURL: c.config.BaseURL, APIKey: key, HTTPClient: client}, c.config.PricedModel(model))
}

func confirmedQuotedUsage(usage *ai.Usage) bool {
	return usage != nil && usage.Cost != nil && finiteNonnegative(*usage.Cost)
}

// settle runs under the quote lock so a concurrent dispatch sees the actual
// receipt and any hold before it can spend again.
func (q *QuoteBudget) settle(ctx context.Context, model string, usage *ai.Usage, err error) (result error) {
	defer func() {
		if q.SaveSpend != nil {
			if saveErr := q.SaveSpend(q.spent, q.held); saveErr != nil {
				if q.held == nil {
					q.held = ErrQuoteUnconfirmed
				}
				result = errors.Join(result, q.held, saveErr)
			}
		}
	}()

	if !confirmedQuotedUsage(usage) {
		q.held = ErrQuoteUnconfirmed
		return errors.Join(err, q.held)
	}
	q.spent += *usage.Cost
	ceiling := q.USD * (1 + QuoteOverrunMargin)
	if q.spent <= ceiling {
		return err
	}
	event := &QuoteOverrun{QuoteID: q.ID, Model: model, ApprovedUSD: q.USD, CeilingUSD: ceiling, ActualUSD: q.spent}
	q.held = event
	slog.ErrorContext(ctx, "provider quote overrun", "quote_id", event.QuoteID, "model", event.Model,
		"approved_usd", event.ApprovedUSD, "ceiling_usd", event.CeilingUSD, "actual_usd", event.ActualUSD)
	if q.RecordOverrun != nil {
		err = errors.Join(err, q.RecordOverrun(context.WithoutCancel(ctx), *event))
	}
	return errors.Join(err, q.held)
}

func (q *QuoteBudget) reconcileCharge(ctx context.Context, model string, usd float64) {
	if q.ScopeLock != nil {
		q.ScopeLock.Lock()
		defer q.ScopeLock.Unlock()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if !errors.Is(q.held, ErrQuoteUnconfirmed) {
		return
	}
	q.held = nil
	err := q.settle(ctx, model, &ai.Usage{Cost: &usd}, nil)
	if err != nil && !errors.Is(err, ErrQuoteOverrun) {
		slog.ErrorContext(ctx, "could not settle quoted provider receipt", "quote_id", q.ID, "actual_usd", usd, "error", err)
	}
}

type quoteReservationKey struct{}

// WithQuoteReservation checks the bounded request against shared limits just
// before transport. SaveSpend releases the reservation even if nothing is sent.
func WithQuoteReservation(ctx context.Context, reserve func(context.Context, float64) error) context.Context {
	return context.WithValue(ctx, quoteReservationKey{}, reserve)
}

func QuoteReservationFrom(ctx context.Context) func(context.Context, float64) error {
	reserve, _ := ctx.Value(quoteReservationKey{}).(func(context.Context, float64) error)
	return reserve
}

type quoteBudgetContextKey struct{}

func WithQuoteBudget(ctx context.Context, q *QuoteBudget) context.Context {
	return context.WithValue(ctx, quoteBudgetContextKey{}, q)
}

func QuoteBudgetFrom(ctx context.Context) *QuoteBudget {
	q, _ := ctx.Value(quoteBudgetContextKey{}).(*QuoteBudget)
	return q
}
