package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// THE JUDGE AND THE BASELINE (layer C). The judge's model, its listed price,
// Afi's model and its price all come from the flags; the key is read from the
// profile's config inside this process and is never printed, logged or
// written. Both are built by config's one client door and sent through
// internal/provider, like every other model call. The judge asks for exactly
// its model (the provider refuses any other), at temperature 0 with the run's
// seed and a structured answer, under a quote at its listed price; the model
// that served it is returned for eval.Judge to verify on every call. The
// baseline is a plain call on Afi's model, the way Afi's own roles call it,
// and is refused when another model served it.

// errServedBaseline stops a run whose baseline came from another model.
var errServedBaseline = errors.New("baseline: the answer was served by another model")

// errSpendCap refuses a judge or baseline call whose quote would pass -spend-cap.
var errSpendCap = errors.New("the invocation's spend cap is reached")

// JudgeOptions are how the judge's completer is built.
type JudgeOptions struct {
	// KeyProfile is the profile directory whose config holds the key.
	KeyProfile string
	// Reasoning is -judge-reasoning: "" the model's default, "off", or an
	// effort word (provider.ParseEffort).
	Reasoning string
}

// accountFor is the provider settings for model, from the key in
// keyProfile's config ("" is the state root's), through config's one door.
func accountFor(keyProfile, model string) (provider.Config, error) {
	key := config.PersistedAPIKey(keyProfile)
	if key == "" {
		return provider.Config{}, errors.New("the profile holds no provider key")
	}
	return config.ClientConfigFor(modelsource.Set{}.OrDefault(key, config.DefaultBaseURL), model), nil
}

// judgeEffort reads -judge-reasoning; a value the provider cannot send is
// refused before any call.
func judgeEffort(mode string) (provider.Effort, error) {
	effort, ok := provider.ParseEffort(mode)
	if !ok {
		return "", fmt.Errorf("-judge-reasoning %q: want \"\", off or an effort word", mode)
	}
	return effort, nil
}

func init() {
	JudgeCompleter = func(cfg eval.JudgeConfig, o JudgeOptions) (eval.JudgeCompleter, error) {
		effort, err := judgeEffort(o.Reasoning)
		if err != nil {
			return nil, err
		}
		account, err := accountFor(o.KeyProfile, cfg.Model)
		if err != nil {
			return nil, err
		}
		return providerJudge{cfg: cfg, account: account, effort: effort}, nil
	}
	BaselineCompleter = func(rates triage.Rates, keyProfile string) (wire.Completer, error) {
		account, err := accountFor(keyProfile, rates.Model)
		if err != nil {
			return nil, err
		}
		return providerText{config: account, rates: rates}, nil
	}
}

// schemaFraming bounds the bytes the structured-output wrapper adds around a
// schema ({"type":"json_schema","json_schema":{"name":…,"strict":true,…}}).
const schemaFraming = 96

// providerJudge is the judge's eval.JudgeCompleter through internal/provider.
type providerJudge struct {
	cfg     eval.JudgeConfig
	account provider.Config
	// effort is -judge-reasoning; EffortNone leaves the model's default.
	effort provider.Effort
}

func textMessages(system, user string) []ai.Message {
	part := func(role, text string) ai.Message {
		return ai.Message{Role: role, Content: []ai.ContentPart{{Type: "text", Text: text}}}
	}
	return []ai.Message{part("system", system), part("user", user)}
}

func (j providerJudge) Judge(ctx context.Context, req eval.JudgeRequest) (string, string, float64, error) {
	account := j.account
	account.Model = req.Model
	client, err := provider.NewClient(account)
	if err != nil {
		return "", "", 0, err
	}
	messages := textMessages(req.System, req.User)
	bound, err := provider.QuotedPromptTokenBound(messages)
	if err != nil {
		return "", "", 0, err
	}
	if len(req.Schema) > 0 {
		// The funnel counts the response format against the prompt, so the
		// quote covers it too or the answer's allowance is cut to fit.
		bound += len(req.Schema) + schemaFraming
	}
	quote := &provider.QuoteBudget{ID: "afi-eval-judge", Model: req.Model, StrictLimit: true, USD: j.cfg.Cost(bound, req.MaxTokens),
		PromptPerMillion: j.cfg.InputPerMUSD, CompletionPerMillion: j.cfg.OutputPerMUSD}
	// The served model is heard as the provider names it, so an answer that
	// cannot be used is still checked against the judge model.
	var served string
	ctx = provider.WithServedModel(ctx, func(model string) { served = model })
	ctx = provider.WithRequiredModel(ctx, req.Model)
	ctx = provider.WithSeed(ctx, req.Seed)
	if j.effort != provider.EffortNone {
		ctx = provider.WithRequiredReasoningEffort(ctx, j.effort)
	}
	ctx = provider.WithCallTag(provider.WithRole(ctx, lane.RoleAuxiliary), "afi_eval_judge")
	opts := []ai.Option{ai.WithMaxTokens(req.MaxTokens), ai.WithTemperature(req.Temperature)}
	if len(req.Schema) > 0 {
		opts = append(opts, ai.WithSchema(req.Schema))
	}
	reply, err := client.CompleteWithMessages(provider.WithQuoteBudget(ctx, quote), messages, opts...)
	cost := 0.0
	if reply != nil {
		if m := strings.TrimSpace(reply.Model); m != "" {
			served = m
		}
		if reply.Usage != nil {
			cost = j.cfg.Cost(reply.Usage.PromptTokens, reply.Usage.CompletionTokens)
		}
	}
	if err != nil {
		return "", served, cost, errors.New(redact.Secrets(err.Error()))
	}
	if reply == nil {
		return "", served, cost, errors.New("judge: the call returned nothing")
	}
	text := reply.Text()
	if strings.TrimSpace(text) == "" {
		finish, out := "", 0
		if len(reply.Choices) > 0 {
			finish = reply.Choices[0].FinishReason
		}
		if reply.Usage != nil {
			out = reply.Usage.CompletionTokens
		}
		return "", served, cost, fmt.Errorf("%w: empty answer (finish %q, %d output tokens)", eval.ErrJudgeAnswer, finish, out)
	}
	return text, served, cost, nil
}

// providerText is the baseline's wire.Completer: one quoted call on
// rates.Model through the host's provider, reasoning off as Afi's brain
// calls go, refused when another model served it.
type providerText struct {
	config provider.Config
	rates  triage.Rates
}

func (p providerText) Text(ctx context.Context, req wire.TextRequest) (string, float64, error) {
	cfg := p.config
	cfg.Model = p.rates.Model
	client, err := provider.NewClient(cfg)
	if err != nil {
		return "", 0, err
	}
	messages := textMessages(req.System, req.User)
	bound, err := provider.QuotedPromptTokenBound(messages)
	if err != nil {
		return "", 0, err
	}
	usd, err := p.rates.Estimate(bound, req.MaxTokens)
	if err != nil {
		return "", 0, err
	}
	quote := &provider.QuoteBudget{ID: "afi-eval-baseline", Model: p.rates.Model, StrictLimit: true, USD: usd,
		PromptPerMillion: p.rates.InPerM, CompletionPerMillion: p.rates.OutPerM}
	ctx = provider.WithRequiredReasoningEffort(ctx, provider.EffortOff)
	ctx = provider.WithCallTag(provider.WithRole(ctx, lane.RoleAuxiliary), "afi_eval_baseline")
	reply, err := client.CompleteWithMessages(provider.WithQuoteBudget(ctx, quote), messages, ai.WithMaxTokens(req.MaxTokens))
	cost := 0.0
	if reply != nil && reply.Usage != nil && reply.Usage.Cost != nil {
		cost = *reply.Usage.Cost
	}
	if err != nil {
		return "", cost, errors.New(redact.Secrets(err.Error()))
	}
	if reply == nil {
		return "", cost, errors.New("baseline: the call returned nothing")
	}
	if strings.TrimSpace(reply.Model) != p.rates.Model {
		return "", cost, fmt.Errorf("%w: asked %s, served %q", errServedBaseline, p.rates.Model, reply.Model)
	}
	return reply.Text(), cost, nil
}

// --- the invocation's spend: one cap over the judge and the baseline

// spend is what this invocation's judge and baseline calls have cost, and
// its cap (0: none). Each call is quoted before it is sent and refused when
// the quote would pass the cap.
type spend struct {
	cap float64

	mu            sync.Mutex
	judgeUSD      float64
	baselineUSD   float64
	judgeCalls    int
	baselineCalls int
}

func (s *spend) admit(quote float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cap > 0 && s.judgeUSD+s.baselineUSD+quote > s.cap {
		return fmt.Errorf("%w: spent US$%.4f, quote US$%.4f, cap US$%.2f", errSpendCap, s.judgeUSD+s.baselineUSD, quote, s.cap)
	}
	return nil
}

// judgeQuote is what eval.Judge quotes a call at: the prompt's bytes over
// four, and the whole output allowance.
func judgeQuote(cfg eval.JudgeConfig, req eval.JudgeRequest) float64 {
	return cfg.Cost((len(req.System)+len(req.User))/4+1, req.MaxTokens)
}

func baselineQuote(rates triage.Rates, req wire.TextRequest) float64 {
	return rates.Cost((len(req.System)+len(req.User))/4+1, req.MaxTokens)
}

// cappedJudge charges a judge completer's calls to the invocation's spend.
type cappedJudge struct {
	inner eval.JudgeCompleter
	cfg   eval.JudgeConfig
	s     *spend
}

func (c cappedJudge) Judge(ctx context.Context, req eval.JudgeRequest) (string, string, float64, error) {
	if err := c.s.admit(judgeQuote(c.cfg, req)); err != nil {
		return "", "", 0, err
	}
	text, served, cost, err := c.inner.Judge(ctx, req)
	c.s.mu.Lock()
	c.s.judgeUSD += cost
	c.s.judgeCalls++
	c.s.mu.Unlock()
	return text, served, cost, err
}

// cappedText charges a baseline completer's calls to the invocation's spend.
type cappedText struct {
	inner wire.Completer
	rates triage.Rates
	s     *spend
}

func (c cappedText) Text(ctx context.Context, req wire.TextRequest) (string, float64, error) {
	if err := c.s.admit(baselineQuote(c.rates, req)); err != nil {
		return "", 0, err
	}
	text, cost, err := c.inner.Text(ctx, req)
	c.s.mu.Lock()
	c.s.baselineUSD += cost
	c.s.baselineCalls++
	c.s.mu.Unlock()
	return text, cost, err
}

// --- -judge-quote: price every call, make none

// quoteJudge answers every judge call with a valid empty answer from the
// judge model, at its quote.
type quoteJudge struct{ cfg eval.JudgeConfig }

func (q quoteJudge) Judge(_ context.Context, req eval.JudgeRequest) (string, string, float64, error) {
	ans := `{"winner":"tie","why":""}`
	switch {
	case strings.HasPrefix(req.Key, "checkpoint:"):
		ans = `{"missed":[],"noise":[],"wrong":[],"voice":3,"trust":3}`
	case strings.HasPrefix(req.Key, "tone:"):
		ans = `{"chief_of_staff":3,"leads_with_decision":3,"human":3,"not_verbose":3,"no_repetition":3}`
	}
	return ans, q.cfg.Model, judgeQuote(q.cfg, req), nil
}

// quoteText answers every baseline call at its quote.
type quoteText struct{ rates triage.Rates }

func (q quoteText) Text(_ context.Context, req wire.TextRequest) (string, float64, error) {
	return "(quoted, not sent)", baselineQuote(q.rates, req), nil
}

// Quote is what -judge-quote writes to quote.json.
type Quote struct {
	JudgeModel    string  `json:"judgeModel"`
	JudgeCalls    int     `json:"judgeCalls"`
	JudgeUSD      float64 `json:"judgeUsd"`
	BaselineModel string  `json:"baselineModel"`
	BaselineCalls int     `json:"baselineCalls"`
	BaselineUSD   float64 `json:"baselineUsd"`
}

func (q Quote) line() string {
	return fmt.Sprintf("quote: judge %d calls US$%.4f, baseline %d calls US$%.4f, total US$%.4f (upper bound: whole output allowance)",
		q.JudgeCalls, q.JudgeUSD, q.BaselineCalls, q.BaselineUSD, q.JudgeUSD+q.BaselineUSD)
}

func writeQuote(dir string, q Quote) error {
	raw, err := json.MarshalIndent(q, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "quote.json"), raw, 0o644)
}
