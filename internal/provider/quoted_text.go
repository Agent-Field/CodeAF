package provider

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync/atomic"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// QuotedTextLimit is a caller-approved upper bound for one OpenRouter text
// completion. Tariffs are in USD per token. OutputTokens includes thinking.
type QuotedTextLimit struct {
	PromptUSD, CompletionUSD float64
	OutputTokens             int
}

// CompleteQuotedText gives a quote one send through the provider funnel.
// It reports whether a model request was admitted, so an ambiguous receipt
// can retain the reservation while a local refusal releases it.
func CompleteQuotedText(ctx context.Context, cfg Config, messages []ai.Message, limit QuotedTextLimit) (*ai.Response, bool, error) {
	if cfg.BaseURL != "https://openrouter.ai/api/v1" || cfg.Direct || limit.OutputTokens <= 0 ||
		!validQuoteTariff(limit.PromptUSD) || !validQuoteTariff(limit.CompletionUSD) {
		return nil, false, errors.New("a quoted completion needs a capped OpenRouter text route")
	}
	var sent atomic.Bool
	priorGate := cfg.RouteGate
	cfg.RouteGate = func(ctx context.Context, model, tag string) error {
		if model != cfg.Model {
			return errors.New("the model differs from the quote")
		}
		if priorGate != nil {
			if err := priorGate(ctx, model, tag); err != nil {
				return err
			}
		}
		if !sent.CompareAndSwap(false, true) {
			return errors.New("the quote allows one completion send")
		}
		return nil
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if cfg.HTTPClient != nil {
		redirect := client.CheckRedirect
		client = *cfg.HTTPClient
		client.CheckRedirect = redirect
	}
	cfg.HTTPClient = &client
	cfg.OverflowOnPlanPause = false
	requestUSD := 0.0
	cfg.quotedTariff = &maxPrice{Prompt: limit.PromptUSD * 1e6, Completion: limit.CompletionUSD * 1e6, Request: &requestUSD}
	cfg.quotedTokens = limit.OutputTokens
	c, err := NewClient(cfg)
	if err != nil {
		return nil, false, err
	}
	reply, err := c.CompleteWithMessages(ctx, messages, ai.WithMaxTokens(limit.OutputTokens))
	return reply, sent.Load(), err
}

func validQuoteTariff(usd float64) bool {
	return usd >= 0 && !math.IsInf(usd*1e6, 0) && !math.IsNaN(usd)
}
