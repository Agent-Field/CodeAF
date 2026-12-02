// Package prompteval runs the engine's prompt scenario eval: a prompt as the engine sends it, against one model,
// scored by mechanical checks and a blind judge. It is the engine twin of the desk's scripts/afi-prompt-eval and writes
// the same files (ledger.jsonl, records.jsonl, summary.md, summary.json) so before and after runs compare directly.
//
// Scenarios live in each owning package's *_prompteval_test.go and skip unless AFI_PE=1, so ordinary test runs never
// spend model calls:
//
//	set -a; . ~/.config/secrets/.env.keys; set +a
//	AFI_PE=1 AFI_PE_LABEL=titles-before go test ./internal/session -run '^TestPromptEval' -count=1 -timeout 30m
//
// Env: OPENROUTER_API_KEY (read, never written), AFI_PE_MODEL (optional explicit model), AFI_PE_LABEL (output folder, default "run"), AFI_PE_OUT (default
// ~/work/live-proof-shots/afi-prompts/eval2), AFI_PE_N (runs per scenario, default 3), AFI_PE_BUDGET (USD per test,
// default 0.5), AFI_PE_PAR (parallel runs, default 6). Every call's model, provider and cost go to ledger.jsonl.
package prompteval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
)

// Message is one chat message in the OpenAI-compatible shape OpenRouter speaks.
type Message struct {
	Role             string          `json:"role"`
	Content          string          `json:"content"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// ToolCall is one function call the model asked for.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Tool is one function the model may call.
type Tool struct {
	Name        string
	Description string
	Parameters  any
}

// Request is one chat completion. JSONSchema, when set, asks for an object matching it; JSONObject asks for any
// object.
type Request struct {
	Messages   []Message
	Tools      []Tool
	MaxTokens  int
	JSONSchema any
	JSONObject bool
	// Reasoning is the effort hint ("low", "medium"); empty leaves the model's default.
	Reasoning string
	// Temperature, when set, is sent as is (an errand that pins 0 is measured at 0).
	Temperature *float64
}

// Client calls the model and records every call on the ledger.
type Client struct {
	Label  string
	Out    string
	N      int
	Par    int
	model  string
	budget float64
	post   func(ctx context.Context, body []byte) ([]byte, int, error)

	mu     sync.Mutex
	spent  float64
	calls  int
	models map[string]bool
}

// Open returns a client for one eval run, or skips the test unless AFI_PE=1 and a key is set.
func Open(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("AFI_PE") != "1" {
		t.Skip("set AFI_PE=1 to run the prompt eval (it spends model calls)")
	}
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("OPENROUTER_API_KEY is not set")
	}
	home, _ := os.UserHomeDir()
	label := envOr("AFI_PE_LABEL", "run")
	out := filepath.Join(envOr("AFI_PE_OUT", filepath.Join(home, "work/live-proof-shots/afi-prompts/eval2")), label)
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	model := strings.TrimSpace(envOr("AFI_PE_MODEL", config.DefaultFallbackModel))
	c := &Client{Label: label, Out: out, N: envInt("AFI_PE_N", 3), Par: envInt("AFI_PE_PAR", 6), model: model, budget: envFloat("AFI_PE_BUDGET", 0.5), models: map[string]bool{}}
	// The key becomes provider settings only through config's one door (clientdoor law).
	settings := config.ClientConfigFor(modelsource.Set{}.OrDefault(key, config.DefaultBaseURL), model)
	settings.RouteGate = func(_ context.Context, sendingModel, _ string) error {
		if sendingModel != model {
			return fmt.Errorf("the eval selected %s, cannot send to %s", model, sendingModel)
		}
		return nil
	}
	funnel, err := provider.NewClient(settings)
	if err != nil {
		t.Fatal(err)
	}
	c.post = openEvalPost(t, model, evalCompleter{funnel})
	return c
}

func openEvalPost(t *testing.T, model string, door modelapi.Completer) func(context.Context, []byte) ([]byte, int, error) {
	t.Helper()
	server, err := modelapi.Open(modelapi.Config{
		Seat:         model,
		Serves:       func(requested string) bool { return requested == model },
		CompleterFor: func(string) modelapi.Completer { return door },
		Role:         lane.RoleAuxiliary,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	})
	api := server.API()
	return func(ctx context.Context, body []byte) ([]byte, int, error) {
		return evalPost(ctx, modelapi.ChatURL(api.BaseURL), api.Token, body)
	}
}

// evalCompleter keeps the benchmark's endpoint order through the normal model funnel.
type evalCompleter struct{ *provider.Client }

func (c evalCompleter) CompleteWithMessages(ctx context.Context, messages []ai.Message, options ...ai.Option) (*ai.Response, error) {
	ctx = provider.WithLaneChoice(ctx, lane.Choice{Order: []string{"Baidu", "DeepInfra", "Wafer"}})
	return c.Client.CompleteWithMessages(ctx, messages, options...)
}

func evalPost(ctx context.Context, url, token string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return b, res.StatusCode, err
}

// Chat sends one request and returns the model's message. tag names the call on the ledger.
func (c *Client) Chat(ctx context.Context, tag string, r Request) (Message, error) {
	c.mu.Lock()
	over := c.spent >= c.budget
	c.mu.Unlock()
	if over {
		return Message{}, fmt.Errorf("budget of $%.2f reached", c.budget)
	}
	body := map[string]any{"model": c.model, "usage": map[string]any{"include": true}, "messages": r.Messages}
	if r.MaxTokens > 0 {
		body["max_tokens"] = r.MaxTokens
	}
	if len(r.Tools) > 0 {
		tools := make([]map[string]any, 0, len(r.Tools))
		for _, t := range r.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Parameters}})
		}
		body["tools"] = tools
	}
	switch {
	case r.JSONSchema != nil:
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "schema": r.JSONSchema}}
	case r.JSONObject:
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	if r.Reasoning != "" {
		body["reasoning"] = map[string]any{"effort": r.Reasoning}
	}
	if r.Temperature != nil {
		body["temperature"] = *r.Temperature
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Message{}, err
	}
	var last error
	for attempt := 1; attempt <= 3; attempt++ {
		b, status, err := c.post(ctx, raw)
		var j struct {
			Model    string `json:"model"`
			Provider string `json:"provider"`
			Usage    struct {
				Cost             float64 `json:"cost"`
				PromptTokens     int     `json:"prompt_tokens"`
				CompletionTokens int     `json:"completion_tokens"`
			} `json:"usage"`
			Choices []struct {
				Message Message `json:"message"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err == nil {
			_ = json.Unmarshal(b, &j)
		}
		if err != nil || status != http.StatusOK || len(j.Choices) == 0 {
			last = err
			if last == nil {
				msg := ""
				if j.Error != nil {
					msg = j.Error.Message
				}
				last = fmt.Errorf("model call failed: %d %s", status, msg)
			}
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
			continue
		}
		c.mu.Lock()
		c.spent += j.Usage.Cost
		c.calls++
		c.models[j.Model] = true
		c.appendLocked("ledger.jsonl", map[string]any{"tag": tag, "model": j.Model, "provider": j.Provider, "cost": j.Usage.Cost, "in": j.Usage.PromptTokens, "out": j.Usage.CompletionTokens})
		c.mu.Unlock()
		return j.Choices[0].Message, nil
	}
	return Message{}, last
}

func (c *Client) appendLocked(name string, v any) {
	f, err := os.OpenFile(filepath.Join(c.Out, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(v)
	_, _ = f.Write(append(b, '\n'))
}

// Check is one mechanical rule an output keeps or breaks.
type Check struct {
	Name string `json:"name"`
	Pass bool   `json:"pass"`
}

// C builds a check.
func C(name string, pass bool) Check { return Check{Name: name, Pass: pass} }

// Output is what one scenario run produced.
type Output struct {
	// Text is the raw answer (or the final visible reply in a tool loop).
	Text string `json:"text"`
	// Shown is what the reader sees, given to the judge; empty uses Text.
	Shown string `json:"shown,omitempty"`
	// Calls are the tool calls made in a tool loop, in order.
	Calls []Call `json:"calls,omitempty"`
}

// Call is one tool call a scenario's tool loop made and the answer it got.
type Call struct {
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
	Result string         `json:"result"`
}

// Scenario is one prompt situation, run N times.
type Scenario struct {
	ID    string
	Group string
	// Asked describes the situation for the judge: who asked what, and what the input held.
	Asked string
	// Judge says what a great answer looks like; empty skips the judge.
	Judge string
	// ShownMost is how many characters of the output the judge reads; zero is
	// 8000. A tool loop whose receipts are the evidence needs more.
	ShownMost int
	Run       func(ctx context.Context, c *Client, tag string) (Output, error)
	Checks    func(Output) []Check
}

// JudgeSystem is the blind judge's page, shared by every engine scenario.
const JudgeSystem = `You grade one output from a prompt inside a work app, for the person or program that will use it. You see the situation, what good looks like, and the output.

Score 1 to 5:
5 — used unchanged: specific to the situation, nothing invented, the right size and shape, plain wording, every rule in "what good looks like" kept.
4 — one small edit needed.
3 — usable but generic, padded, or missing something the situation gave.
2 — wrong shape, invents facts, or ignores part of the situation.
1 — wrong thing, or nothing usable.

Judge only against "What good looks like" and the situation. Answer with JSON only: {"score": <1-5>, "why": "<one sentence>"}.`

// Judgement is the judge's score and reason.
type Judgement struct {
	Score float64 `json:"score"`
	Why   string  `json:"why"`
}

func (c *Client) judge(ctx context.Context, s Scenario, o Output, tag string) *Judgement {
	if s.Judge == "" {
		return nil
	}
	shown := o.Shown
	if shown == "" {
		shown = o.Text
	}
	most := s.ShownMost
	if most <= 0 {
		most = 8000
	}
	if len(shown) > most {
		shown = shown[:most]
	}
	user := fmt.Sprintf("The situation: %s\n\nWhat good looks like: %s\n\nThe output:\n%s", s.Asked, s.Judge, shown)
	for attempt := 0; attempt < 2; attempt++ {
		suffix := ""
		if attempt > 0 {
			suffix = strconv.Itoa(attempt)
		}
		m, err := c.Chat(ctx, tag+"#judge"+suffix, Request{Messages: []Message{{Role: "system", Content: JudgeSystem}, {Role: "user", Content: user}}, MaxTokens: 4000, Reasoning: "low", JSONObject: true})
		if err != nil {
			continue
		}
		var j Judgement
		if json.Unmarshal([]byte(OneObject(m.Content)), &j) == nil && j.Score > 0 {
			j.Score = min(5, max(1, j.Score))
			return &j
		}
	}
	return nil
}

// OneObject cuts the outermost {...} out of a model answer.
func OneObject(raw string) string {
	a, b := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if a < 0 || b <= a {
		return ""
	}
	return raw[a : b+1]
}

// OneArray cuts the outermost [...] out of a model answer.
func OneArray(raw string) string {
	a, b := strings.Index(raw, "["), strings.LastIndex(raw, "]")
	if a < 0 || b <= a {
		return ""
	}
	return raw[a : b+1]
}

// Row is one scenario run as recorded.
type Row struct {
	ID     string     `json:"id"`
	Group  string     `json:"group"`
	Rep    int        `json:"rep"`
	Checks []Check    `json:"checks"`
	Score  float64    `json:"score"`
	Judge  *Judgement `json:"judge,omitempty"`
	Error  string     `json:"error,omitempty"`
	Output Output     `json:"output"`
}

// Run runs every scenario N times, writes records.jsonl, summary.md and summary.json, and logs one line per run. It
// never fails the test on a low score: the eval measures, the owner compares.
func (c *Client) Run(t *testing.T, scenarios []Scenario) []Row {
	t.Helper()
	ctx := context.Background()
	type job struct {
		s   Scenario
		rep int
	}
	var jobs []job
	only := strings.Fields(strings.ReplaceAll(os.Getenv("AFI_PE_ONLY"), ",", " "))
	for _, s := range scenarios {
		if len(only) > 0 && !contains(only, s.ID) && !contains(only, s.Group) {
			continue
		}
		for i := 0; i < c.N; i++ {
			jobs = append(jobs, job{s, i})
		}
	}
	rows := make([]Row, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, c.Par))
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, j job) {
			defer wg.Done()
			defer func() { <-sem }()
			rows[i] = c.one(ctx, j.s, j.rep)
			c.mu.Lock()
			c.appendLocked("records.jsonl", rows[i])
			c.mu.Unlock()
			t.Log(rowLine(rows[i]))
		}(i, j)
	}
	wg.Wait()
	md, js := Summarize(c.Label, c.modelList(), c.calls, c.spent, c.N, scenarios, rows)
	_ = os.WriteFile(filepath.Join(c.Out, "summary.md"), []byte(md), 0o644)
	_ = os.WriteFile(filepath.Join(c.Out, "summary.json"), js, 0o644)
	t.Log("\n" + md)
	return rows
}

func (c *Client) one(ctx context.Context, s Scenario, rep int) (row Row) {
	tag := fmt.Sprintf("%s.%d", s.ID, rep)
	row = Row{ID: s.ID, Group: s.Group, Rep: rep}
	defer func() {
		if r := recover(); r != nil {
			row.Checks, row.Score, row.Error = []Check{C("ran", false)}, 0, fmt.Sprint(r)
		}
	}()
	o, err := s.Run(ctx, c, tag)
	if err != nil {
		row.Checks, row.Error = []Check{C("ran", false)}, err.Error()
		return row
	}
	row.Output = o
	row.Checks = s.Checks(o)
	pass := 0
	for _, ch := range row.Checks {
		if ch.Pass {
			pass++
		}
	}
	if len(row.Checks) > 0 {
		row.Score = float64(pass) / float64(len(row.Checks))
	}
	row.Judge = c.judge(ctx, s, o, tag)
	return row
}

func rowLine(r Row) string {
	var failed []string
	for _, ch := range r.Checks {
		if !ch.Pass {
			failed = append(failed, "✗"+ch.Name)
		}
	}
	j := ""
	if r.Judge != nil {
		j = fmt.Sprintf(" judge %.0f", r.Judge.Score)
	}
	e := ""
	if r.Error != "" {
		e = " [" + trunc(r.Error, 80) + "]"
	}
	return fmt.Sprintf("%s.%d %.0f%%%s %s%s", r.ID, r.Rep, r.Score*100, j, strings.Join(failed, " "), e)
}

func (c *Client) modelList() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for m := range c.models {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// Summarize renders the run's summary tables (markdown) and its JSON twin.
func Summarize(label string, models []string, calls int, spent float64, n int, scenarios []Scenario, rows []Row) (string, []byte) {
	var groups []string
	seen := map[string]bool{}
	for _, s := range scenarios {
		if !seen[s.Group] {
			seen[s.Group] = true
			groups = append(groups, s.Group)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Prompt eval — %s\n\nModel: %s · calls %d · spend $%.4f · %d run(s) per scenario\n\n| Group | Checks passed | All checks pass | Judge (1–5) |\n|---|---|---|---|\n", label, strings.Join(models, ", "), calls, spent, n)
	type agg struct{ Checks, AllPass, Judge float64 }
	sum := map[string]agg{}
	line := func(name string, rs []Row, bold bool) {
		if len(rs) == 0 {
			return
		}
		var ck, ap, jd []float64
		for _, r := range rs {
			ck = append(ck, r.Score)
			ap = append(ap, b2f(r.Score == 1))
			if r.Judge != nil {
				jd = append(jd, r.Judge.Score)
			}
		}
		a := agg{mean(ck), mean(ap), mean(jd)}
		sum[name] = a
		js := "–"
		if len(jd) > 0 {
			js = fmt.Sprintf("%.2f", a.Judge)
		}
		f := "| %s | %.0f%% | %.0f%% | %s |\n"
		if bold {
			f = "| **%s** | **%.0f%%** | **%.0f%%** | **%s** |\n"
		}
		fmt.Fprintf(&b, f, name, a.Checks*100, a.AllPass*100, js)
	}
	for _, g := range groups {
		var rs []Row
		for _, r := range rows {
			if r.Group == g {
				rs = append(rs, r)
			}
		}
		line(g, rs, false)
	}
	line("all", rows, true)
	b.WriteString("\n## Per scenario\n\n| Scenario | Checks | All pass | Judge | Failed checks |\n|---|---|---|---|---|\n")
	per := map[string]agg{}
	for _, s := range scenarios {
		var ck, ap, jd []float64
		failed := map[string]bool{}
		var fl []string
		for _, r := range rows {
			if r.ID != s.ID {
				continue
			}
			ck = append(ck, r.Score)
			ap = append(ap, b2f(r.Score == 1))
			if r.Judge != nil {
				jd = append(jd, r.Judge.Score)
			}
			for _, ch := range r.Checks {
				if !ch.Pass && !failed[ch.Name] {
					failed[ch.Name] = true
					fl = append(fl, ch.Name)
				}
			}
		}
		if len(ck) == 0 {
			continue
		}
		per[s.ID] = agg{mean(ck), mean(ap), mean(jd)}
		js := "–"
		if len(jd) > 0 {
			js = fmt.Sprintf("%.1f", mean(jd))
		}
		fmt.Fprintf(&b, "| %s | %.0f%% | %.0f%% | %s | %s |\n", s.ID, mean(ck)*100, mean(ap)*100, js, strings.Join(fl, ", "))
	}
	out, _ := json.MarshalIndent(map[string]any{"label": label, "models": models, "calls": calls, "spent": spent, "n": n, "groups": sum, "scenarios": per}, "", " ")
	return b.String(), out
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return d
}

func envFloat(k string, d float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil && v > 0 {
		return v
	}
	return d
}

// Loop runs a tool loop: the model answers, each tool call is answered by answer, until the model stops calling tools
// or steps run out. It returns every visible message joined and the calls in order.
func (c *Client) Loop(ctx context.Context, tag string, msgs []Message, tools []Tool, steps int, answer func(name string, args map[string]any) string) (Output, error) {
	var o Output
	var said []string
	for step := 0; step < steps; step++ {
		m, err := c.Chat(ctx, fmt.Sprintf("%s#%d", tag, step), Request{Messages: msgs, Tools: tools, MaxTokens: 8000})
		if err != nil {
			return o, err
		}
		msgs = append(msgs, Message{Role: "assistant", Content: m.Content, ToolCalls: m.ToolCalls, ReasoningDetails: m.ReasoningDetails})
		if s := strings.TrimSpace(m.Content); s != "" {
			said = append(said, s)
		}
		if len(m.ToolCalls) == 0 {
			break
		}
		for _, tc := range m.ToolCalls {
			args := map[string]any{}
			_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
			res := answer(tc.Function.Name, args)
			o.Calls = append(o.Calls, Call{Name: tc.Function.Name, Args: args, Result: trunc(res, 600)})
			msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Content: res})
		}
	}
	o.Text = strings.Join(said, "\n\n")
	return o, nil
}
