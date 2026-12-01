package provider

import (
	"context"
	"errors"
	"math"
	"sync"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

const QuoteOverrunMargin = 0.25

var (
	ErrQuotePrompt      = errors.New("prompt costs more than the approved quote")
	ErrQuoteOverrun     = errors.New("provider charge exceeded the approved quote plus 25%; approve a fresh quote")
	ErrQuoteUnconfirmed = errors.New("provider charge could not be confirmed; approve a fresh quote")
)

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
		if len(m.ToolCalls) != 0 || (m.Role != "system" && m.Role != "user" && m.Role != "assistant") {
			return 0, errors.New("quoted text calls do not accept tool messages")
		}
		count += 16
		for _, p := range m.Content {
			if p.Type != "text" {
				return 0, errors.New("quoted text calls accept only text")
			}
			count += len(p.Text)
		}
	}
	return count, nil
}

func (c *Client) CompleteWithinQuote(ctx context.Context, q *QuoteBudget, messages []ai.Message, maxOutput int) (*ai.Response, error) {
	if q == nil || q.ID == "" || q.Model == "" || q.Model != c.config.Model || maxOutput <= 0 ||
		!finiteNonnegative(q.USD) || !finiteNonnegative(q.USD*(1+QuoteOverrunMargin)) ||
		!finiteNonnegative(q.PromptPerMillion) || !finiteNonnegative(q.CompletionPerMillion) {
		return nil, errors.New("quoted completion needs an approved budget, matching model and finite prices")
	}
	count, err := QuotedPromptTokenBound(messages)
	if err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.held != nil {
		return nil, q.held
	}
	input := float64(count) * q.PromptPerMillion / 1e6
	if input > q.USD-q.spent {
		return nil, ErrQuotePrompt
	}
	ceiling := q.USD * (1 + QuoteOverrunMargin)
	dispatchCeiling := ceiling
	if q.StrictLimit {
		dispatchCeiling = q.USD
	}
	if q.CompletionPerMillion > 0 {
		affordable := (dispatchCeiling - q.spent - input) * 1e6 / q.CompletionPerMillion
		if affordable < float64(maxOutput) {
			maxOutput = int(math.Floor(affordable))
		}
	}
	if maxOutput < 1 {
		return nil, ErrQuotePrompt
	}
	reply, err := c.CompleteQuoted(ctx, messages, maxOutput, q.PromptPerMillion, q.CompletionPerMillion)
	if reply == nil || reply.Usage == nil || reply.Usage.Cost == nil || !finiteNonnegative(*reply.Usage.Cost) {
		q.held = ErrQuoteUnconfirmed
		return reply, errors.Join(err, q.held)
	}
	q.spent += *reply.Usage.Cost
	if q.spent > ceiling {
		event := &QuoteOverrun{QuoteID: q.ID, Model: q.Model, ApprovedUSD: q.USD, CeilingUSD: ceiling, ActualUSD: q.spent}
		q.held = event
		if q.RecordOverrun != nil {
			err = errors.Join(err, q.RecordOverrun(context.WithoutCancel(ctx), *event))
		}
		// Keep the response for accounting even when the caller must refuse
		// the content and request a fresh quote.
		return reply, errors.Join(err, q.held)
	}
	return reply, err
}

type quoteBudgetContextKey struct{}

func WithQuoteBudget(ctx context.Context, q *QuoteBudget) context.Context {
	return context.WithValue(ctx, quoteBudgetContextKey{}, q)
}
