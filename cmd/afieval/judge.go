package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// THE JUDGE AND THE BASELINE (layer C). The judge's model, its listed price,
// Afi's model and its price all come from the flags; the key is read from the
// profile's config inside this process and is never printed, logged or
// written. The judge is one OpenRouter call per request on exactly its
// model: temperature 0, the run's seed, a structured answer, no fallback to
// another model and no parameter dropped (the router refuses instead). Its
// served model is returned for eval.Judge to verify on every call. The
// baseline is a plain call on Afi's model through the host's provider, the
// way Afi's own roles call it, and is refused when another model served it.

// errServedBaseline stops a run whose baseline came from another model.
var errServedBaseline = errors.New("baseline: the answer was served by another model")

// errSpendCap refuses a judge or baseline call whose quote would pass -spend-cap.
var errSpendCap = errors.New("the invocation's spend cap is reached")

// JudgeOptions are how the judge's completer is built.
type JudgeOptions struct {
	// KeyProfile is the profile directory whose config holds the key.
	KeyProfile string
	// Reasoning is -judge-reasoning (reasoningBody).
	Reasoning string
}

// keyOf is the provider key in keyProfile's config ("" is the state root's).
func keyOf(keyProfile string) (string, error) {
	key := config.PersistedAPIKey(keyProfile)
	if key == "" {
		return "", errors.New("the profile holds no provider key")
	}
	return key, nil
}

func init() {
	JudgeCompleter = func(cfg eval.JudgeConfig, o JudgeOptions) (eval.JudgeCompleter, error) {
		key, err := keyOf(o.KeyProfile)
		if err != nil {
			return nil, err
		}
		return routerJudge{cfg: cfg, key: key, baseURL: config.DefaultBaseURL, http: &http.Client{Timeout: 3 * time.Minute},
			reasoning: o.Reasoning}, nil
	}
	BaselineCompleter = func(rates triage.Rates, keyProfile string) (wire.Completer, error) {
		key, err := keyOf(keyProfile)
		if err != nil {
			return nil, err
		}
		return providerText{config: provider.Config{APIKey: key, BaseURL: config.DefaultBaseURL}, rates: rates}, nil
	}
}

// routerJudge is the judge's eval.JudgeCompleter on an OpenRouter-compatible
// chat completions endpoint.
type routerJudge struct {
	cfg     eval.JudgeConfig
	key     string
	baseURL string
	http    *http.Client
	// reasoning is -judge-reasoning: "" leaves the model's default, "off"
	// turns its thinking off, a number caps its thinking tokens, any other
	// word is the effort asked for.
	reasoning string
}

// reasoningBody is the request's reasoning object for -judge-reasoning.
func reasoningBody(mode string) map[string]any {
	switch mode {
	case "":
		return nil
	case "off":
		return map[string]any{"enabled": false}
	}
	if n, err := strconv.Atoi(mode); err == nil && n > 0 {
		return map[string]any{"max_tokens": n}
	}
	return map[string]any{"effort": mode}
}

func (j routerJudge) Judge(ctx context.Context, req eval.JudgeRequest) (string, string, float64, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	body := map[string]any{
		"model":       req.Model,
		"messages":    []msg{{"system", req.System}, {"user", req.User}},
		"temperature": req.Temperature,
		"seed":        req.Seed,
		"max_tokens":  req.MaxTokens,
		"provider":    map[string]any{"allow_fallbacks": false, "require_parameters": true},
		"usage":       map[string]any{"include": true},
	}
	if r := reasoningBody(j.reasoning); r != nil {
		body["reasoning"] = r
	}
	if len(req.Schema) > 0 {
		body["response_format"] = map[string]any{"type": "json_schema",
			"json_schema": map[string]any{"name": "rubric", "schema": req.Schema}}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", "", 0, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(j.baseURL, "/")+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", "", 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+j.key)
	resp, err := j.http.Do(hr)
	if err != nil {
		return "", "", 0, j.scrub(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", 0, j.scrub(err)
	}
	if resp.StatusCode >= 300 {
		// Scrub the whole body before cutting it, so a key the cut would
		// split is still removed whole.
		snippet := j.scrub(errors.New(string(out))).Error()
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		return "", "", 0, fmt.Errorf("judge: HTTP %d: %s", resp.StatusCode, snippet)
	}
	var r struct {
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   string `json:"content"`
				Reasoning string `json:"reasoning"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			Details          *struct {
				Reasoning int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return "", "", 0, fmt.Errorf("judge: unreadable answer: %w", err)
	}
	cost := 0.0
	if r.Usage != nil {
		cost = j.cfg.Cost(r.Usage.PromptTokens, r.Usage.CompletionTokens)
	}
	if len(r.Choices) == 0 {
		return "", r.Model, cost, errors.New("judge: the answer has no choice")
	}
	c := r.Choices[0]
	if strings.TrimSpace(c.Message.Content) == "" {
		out, reasoning := 0, 0
		if r.Usage != nil {
			out = r.Usage.CompletionTokens
			if r.Usage.Details != nil {
				reasoning = r.Usage.Details.Reasoning
			}
		}
		return "", r.Model, cost, fmt.Errorf("%w: empty answer (finish %q, %d output tokens, %d reasoning, %d reasoning chars)",
			eval.ErrJudgeAnswer, c.FinishReason, out, reasoning, len(c.Message.Reasoning))
	}
	return c.Message.Content, r.Model, cost, nil
}

// scrub takes the key, and anything shaped like a secret, out of an error.
func (j routerJudge) scrub(err error) error {
	msg := err.Error()
	if j.key != "" {
		msg = strings.ReplaceAll(msg, j.key, "[key]")
	}
	return errors.New(redact.Secrets(msg))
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
	part := func(role, text string) ai.Message {
		return ai.Message{Role: role, Content: []ai.ContentPart{{Type: "text", Text: text}}}
	}
	messages := []ai.Message{part("system", req.System), part("user", req.User)}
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
