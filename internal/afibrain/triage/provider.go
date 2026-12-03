package triage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// ProviderCompleter is a direct Completer: one quoted OpenRouter call on
// Price.Model, priced at Price, with a json_schema response format. Whoever
// builds it supplies the model and its rates; an unknown price refuses. The call goes through the
// provider's quote check (price-capped route, no fallbacks, a prompt priced
// before it is sent, the charge confirmed after), so a reply without a
// confirmed cost is an error. Config comes from the host's settings; its key
// is never logged, printed or put in a prompt.
type ProviderCompleter struct {
	Config provider.Config
	Price  Rates
}

// Rates is the price the completer was built with.
func (p ProviderCompleter) Rates(context.Context) (Rates, error) {
	if !p.Price.Known() {
		return Rates{}, ErrUnpriced
	}
	return p.Price, nil
}

// Complete sends one structured request.
func (p ProviderCompleter) Complete(ctx context.Context, req StructuredRequest) ([]byte, Usage, error) {
	if req.MaxTokens <= 0 || len(req.Schema) == 0 || !json.Valid(req.Schema) {
		return nil, Usage{}, errors.New("afibrain: a triage call needs an output bound and a schema")
	}
	if !p.Price.Known() {
		return nil, Usage{}, ErrUnpriced
	}
	cfg := p.Config
	cfg.Model = p.Price.Model
	client, err := provider.NewClient(cfg)
	if err != nil {
		return nil, Usage{}, err
	}
	messages := []ai.Message{text("system", req.System), text("user", req.User)}
	format := &ai.ResponseFormat{Type: "json_schema", JSONSchema: &ai.JSONSchema{Name: req.SchemaName, Schema: json.RawMessage(req.Schema)}}
	quote, err := triageQuote(p.Price, messages, format, req.MaxTokens)
	if err != nil {
		return nil, Usage{}, err
	}
	ctx = provider.WithCallTag(provider.WithRole(ctx, lane.RoleAuxiliary), "afi_brain_triage")
	reply, err := client.CompleteWithMessages(provider.WithQuoteBudget(ctx, quote), messages,
		ai.WithMaxTokens(req.MaxTokens),
		func(r *ai.Request) error { r.ResponseFormat = format; return nil })
	u := usageOf(reply)
	if err != nil {
		return nil, u, err
	}
	if reply == nil {
		return nil, u, errors.New("afibrain: the triage call returned nothing")
	}
	return []byte(reply.Text()), u, nil
}

// triageQuote prices the call at its rates before it is sent: the prompt's
// byte bound plus the schema, and the whole output allowance.
func triageQuote(rates Rates, messages []ai.Message, format *ai.ResponseFormat, maxOut int) (*provider.QuoteBudget, error) {
	bound, err := provider.QuotedPromptTokenBound(messages)
	if err != nil {
		return nil, err
	}
	shape, err := json.Marshal(format)
	if err != nil {
		return nil, err
	}
	usd, err := rates.Estimate(bound+len(shape), maxOut)
	if err != nil {
		return nil, err
	}
	return &provider.QuoteBudget{
		ID: "afi-brain-triage", Model: rates.Model, StrictLimit: true, USD: usd,
		PromptPerMillion: rates.InPerM, CompletionPerMillion: rates.OutPerM,
	}, nil
}

func usageOf(reply *ai.Response) Usage {
	if reply == nil {
		return Usage{}
	}
	u := Usage{Model: reply.Model}
	if reply.Usage != nil {
		u.InTokens, u.OutTokens = reply.Usage.PromptTokens, reply.Usage.CompletionTokens
		if reply.Usage.Cost != nil {
			u.CostUSD = *reply.Usage.Cost
		}
	}
	return u
}

func text(role, content string) ai.Message {
	return ai.Message{Role: role, Content: []ai.ContentPart{{Type: "text", Text: content}}}
}
