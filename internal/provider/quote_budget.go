package provider

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sync"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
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

func (c *Client) CompleteWithinQuote(ctx context.Context, q *QuoteBudget, messages []ai.Message, maxOutput int) (*ai.Response, error) {
	request, err := c.newRequest(messages, []ai.Option{ai.WithMaxTokens(maxOutput)})
	if err != nil {
		return nil, err
	}
	return c.completeBudgetedRequest(ctx, q, request)
}

func (c *Client) completeBudgetedRequest(ctx context.Context, q *QuoteBudget, request *ai.Request) (*ai.Response, error) {
	if c.config.Direct || c.config.BaseURL != "https://openrouter.ai/api/v1" || q == nil || q.ID == "" || q.Model == "" || q.Model != c.modelFor(request) ||
		!finiteNonnegative(q.USD) || !finiteNonnegative(q.USD*(1+QuoteOverrunMargin)) ||
		!finiteNonnegative(q.PromptPerMillion) || !finiteNonnegative(q.CompletionPerMillion) {
		return nil, ErrQuoteUnsupported
	}
	count, err := QuotedPromptTokenBound(request.Messages)
	if err != nil {
		return nil, err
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
	request.MaxTokens = &maxOutput
	reply, err := c.completeQuotedRequest(ctx, request, q.PromptPerMillion, q.CompletionPerMillion)
	var usage *ai.Usage
	if reply != nil {
		usage = reply.Usage
	}
	return reply, q.settle(ctx, usage, err)
}

// settle runs under the quote lock so a concurrent dispatch sees the actual
// receipt and any hold before it can spend again.
func (q *QuoteBudget) settle(ctx context.Context, usage *ai.Usage, err error) error {
	if usage == nil || usage.Cost == nil || !finiteNonnegative(*usage.Cost) {
		q.held = ErrQuoteUnconfirmed
		return errors.Join(err, q.held)
	}
	q.spent += *usage.Cost
	ceiling := q.USD * (1 + QuoteOverrunMargin)
	if q.spent <= ceiling {
		return err
	}
	event := &QuoteOverrun{QuoteID: q.ID, Model: q.Model, ApprovedUSD: q.USD, CeilingUSD: ceiling, ActualUSD: q.spent}
	q.held = event
	slog.ErrorContext(ctx, "provider quote overrun", "quote_id", event.QuoteID, "model", event.Model,
		"approved_usd", event.ApprovedUSD, "ceiling_usd", event.CeilingUSD, "actual_usd", event.ActualUSD)
	if q.RecordOverrun != nil {
		err = errors.Join(err, q.RecordOverrun(context.WithoutCancel(ctx), *event))
	}
	return errors.Join(err, q.held)
}

type quoteBudgetContextKey struct{}

func WithQuoteBudget(ctx context.Context, q *QuoteBudget) context.Context {
	return context.WithValue(ctx, quoteBudgetContextKey{}, q)
}

func QuoteBudgetFrom(ctx context.Context) *QuoteBudget {
	q, _ := ctx.Value(quoteBudgetContextKey{}).(*QuoteBudget)
	return q
}
