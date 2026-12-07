package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// testKey stands in for a provider key; it must never surface in an error.
var testKey = "sk-or-v1-" + strings.Repeat("0123456789abcdef", 4)

var judgeCfg = eval.JudgeConfig{Model: "vendor/judge-a", InputPerMUSD: 1, OutputPerMUSD: 3, BaselineModel: "vendor/model-a"}

// judgeRouter is a fake router: it lists the judge model's endpoint prices,
// answers every completion with status and reply, and keeps each completion
// body.
type judgeRouter struct {
	mu     sync.Mutex
	status int
	reply  string
	bodies []map[string]any
}

func (f *judgeRouter) RoundTrip(r *http.Request) (*http.Response, error) {
	answer := func(status int, body string) *http.Response {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}
	}
	if r.Method == http.MethodGet {
		return answer(http.StatusOK, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000003"}}]}}`), nil
	}
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	f.mu.Unlock()
	return answer(f.status, f.reply), nil
}

func (f *judgeRouter) sent(t *testing.T) []map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bodies) == 0 {
		t.Fatal("no completion was sent")
	}
	return append([]map[string]any(nil), f.bodies...)
}

// testJudge is the judge's adapter on a fake router. A test may build the
// account by hand; the program builds it only through config.ClientConfigFor.
func testJudge(router *judgeRouter, effort provider.Effort) providerJudge {
	return providerJudge{cfg: judgeCfg, effort: effort, account: provider.Config{APIKey: testKey,
		BaseURL: "https://openrouter.ai/api/v1", HTTPClient: &http.Client{Transport: router}, SingleSendTransport: true}}
}

// answered is a router reply from model with text and the given usage.
func answered(model, text, finish string, in, out int) string {
	reply, _ := json.Marshal(map[string]any{
		"model":   model,
		"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"role": "assistant", "content": text}}},
		"usage":   map[string]any{"prompt_tokens": in, "completion_tokens": out, "cost": judgeCfg.Cost(in, out)},
	})
	return string(reply)
}

// The judge's adapter goes through the provider funnel in one quoted call and
// asks for exactly the judge model at temperature 0 with the run's seed and a
// structured answer, reports the model that served the call, and prices it at
// the configured listed rates.
func TestTheJudgeAsksForItsModelAtTemperatureZeroWithTheSeedAndNoFallback(t *testing.T) {
	router := &judgeRouter{status: http.StatusOK, reply: answered("vendor/judge-a", `{"winner":"A","why":"x"}`, "stop", 30, 100)}
	text, served, cost, err := testJudge(router, provider.EffortNone).Judge(context.Background(), eval.JudgeRequest{Key: "pairwise:baseline:0", Model: "vendor/judge-a",
		System: "sys", User: "usr", Schema: json.RawMessage(`{"type":"object"}`), MaxTokens: 150, Temperature: 0, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if text != `{"winner":"A","why":"x"}` || served != "vendor/judge-a" || cost < 0.00033-1e-12 || cost > 0.00033+1e-12 {
		t.Fatalf("text %q served %q cost %v", text, served, cost)
	}
	bodies := router.sent(t)
	if len(bodies) != 1 {
		t.Fatalf("%d calls, want 1", len(bodies))
	}
	body := bodies[0]
	temp, hasTemp := body["temperature"]
	if body["model"] != "vendor/judge-a" || !hasTemp || temp != 0.0 || body["seed"] != 7.0 || body["max_tokens"] != 150.0 {
		t.Fatalf("body %v", body)
	}
	if rf, _ := body["response_format"].(map[string]any); rf["type"] != "json_schema" {
		t.Fatalf("response_format %v", body["response_format"])
	}
	if pv, _ := body["provider"].(map[string]any); pv["allow_fallbacks"] != false || pv["require_parameters"] != true {
		t.Fatalf("provider %v", body["provider"])
	}
	if _, ok := body["models"]; ok {
		t.Fatal("a model list lets the router serve another model")
	}
}

// A judge answered by another model is reported as that model, so the eval
// stops the run instead of scoring with it.
func TestTheJudgeReportsTheModelThatServedIt(t *testing.T) {
	router := &judgeRouter{status: http.StatusOK, reply: answered("vendor/other", "{}", "stop", 1, 1)}
	_, served, _, _ := testJudge(router, provider.EffortNone).Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", MaxTokens: 10})
	if served != "vendor/other" {
		t.Fatalf("served %q, want vendor/other", served)
	}
}

// -judge-reasoning sets the judge's thinking: nothing by default, off, or
// the effort asked for; anything else is refused before a call is made.
func TestJudgeReasoningIsSentAsAsked(t *testing.T) {
	router := &judgeRouter{status: http.StatusOK, reply: answered("vendor/judge-a", "{}", "stop", 1, 1)}
	for _, mode := range []string{"", "off", "low"} {
		effort, err := judgeEffort(mode)
		if err != nil {
			t.Fatalf("%q: %v", mode, err)
		}
		if _, _, _, err := testJudge(router, effort).Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", MaxTokens: 10}); err != nil {
			t.Fatal(err)
		}
		bodies := router.sent(t)
		got := bodies[len(bodies)-1]["reasoning"]
		r, _ := got.(map[string]any)
		switch mode {
		case "":
			if got != nil {
				t.Errorf("default: reasoning %v, want none", got)
			}
		case "off":
			if r["enabled"] != false && r["effort"] != "none" {
				t.Errorf("off: reasoning %v, want it turned off", got)
			}
		case "low":
			if r["effort"] != "low" {
				t.Errorf("low: reasoning %v, want effort low", got)
			}
		}
	}
	if _, err := judgeEffort("256"); err == nil {
		t.Fatal("a token count is not an effort word and must be refused")
	}
}

// An empty answer says why: a thinking model can spend the whole output
// allowance before it answers.
func TestAnEmptyJudgeAnswerSaysWhy(t *testing.T) {
	router := &judgeRouter{status: http.StatusOK, reply: answered("vendor/judge-a", "", "length", 5, 600)}
	_, served, cost, err := testJudge(router, provider.EffortNone).Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", MaxTokens: 600})
	if !errors.Is(err, eval.ErrJudgeAnswer) || !strings.Contains(err.Error(), "600 output tokens") || served != "vendor/judge-a" || cost <= 0 {
		t.Fatalf("err %v served %q cost %v", err, served, cost)
	}
}

// A refused call says why without ever echoing the key.
func TestAJudgeErrorNeverCarriesTheKey(t *testing.T) {
	router := &judgeRouter{status: http.StatusBadRequest, reply: `{"error":{"message":"bad key ` + testKey + `"}}`}
	_, _, _, err := testJudge(router, provider.EffortNone).Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", System: "s", User: "u", MaxTokens: 10})
	if err == nil || strings.Contains(err.Error(), testKey) {
		t.Fatalf("err %v", err)
	}
}

// scriptedJudge answers every rubric, tone and pairwise call as the judge
// model and counts them.
type scriptedJudge struct {
	mu     sync.Mutex
	served string
	calls  int
}

func (s *scriptedJudge) Judge(_ context.Context, req eval.JudgeRequest) (string, string, float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	switch {
	case strings.HasPrefix(req.Key, "checkpoint:"):
		return `{"missed":[],"noise":["The Air Canada refund"],"wrong":[],"voice":4,"trust":4}`, s.served, 0.001, nil
	case strings.HasPrefix(req.Key, "tone:"):
		return `{"chief_of_staff":4,"leads_with_decision":4,"human":4,"not_verbose":4,"no_repetition":4}`, s.served, 0.001, nil
	}
	return `{"winner":"A","why":"x"}`, s.served, 0.001, nil
}

type scriptedBaseline struct{ calls int }

func (b *scriptedBaseline) Text(context.Context, wire.TextRequest) (string, float64, error) {
	b.calls++
	return "Your inbox: a trip, some receipts.", 0.0001, nil
}

// -live judges the run's recorded answers: a live export (or the cassette)
// replays offline and the judge scores its checkpoints, so a live run's
// answers are judged without triaging them again.
func TestLiveJudgesTheRecordedAnswers(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	jc := &scriptedJudge{served: "vendor/judge-a"}
	bc := &scriptedBaseline{}
	var gotCfg eval.JudgeConfig
	JudgeCompleter = func(cfg eval.JudgeConfig, _ JudgeOptions) (eval.JudgeCompleter, error) { gotCfg = cfg; return jc, nil }
	BaselineCompleter = func(triage.Rates, string) (wire.Completer, error) { return bc, nil }
	defer func() { JudgeCompleter, BaselineCompleter = nil, nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	run(append([]string{"-scenario", scenario, "-out", dir}, liveFlags...), &out, &errb)
	raw, err := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if err != nil || json.Unmarshal(raw, &b) != nil {
		t.Fatalf("runs.json %v; stderr %q", err, errb.String())
	}
	if len(b.Judge) != 1 || len(b.Judge[0].Checkpoints) != 5 || bc.calls != 5 || gotCfg.InputPerMUSD != 1 || gotCfg.OutputPerMUSD != 3 {
		t.Fatalf("judge %+v, baseline calls %d, cfg %+v; stderr %q", b.Judge, bc.calls, gotCfg, errb.String())
	}
	if b.Runs[0].Model != "vendor/model-a" {
		t.Fatalf("the recorded answers are priced as Afi's model: %q", b.Runs[0].Model)
	}
}

// -judge-at extra judges only the moments where Needs you holds a row the
// oracle does not expect (the Dot week's cassette has none), and
// -judge-pairwise-max spreads the baseline comparisons.
func TestJudgeAtExtraJudgesOnlyTheMomentsWithUnexpectedRows(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	jc := &scriptedJudge{served: "vendor/judge-a"}
	bc := &scriptedBaseline{}
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) { return jc, nil }
	BaselineCompleter = func(triage.Rates, string) (wire.Completer, error) { return bc, nil }
	defer func() { JudgeCompleter, BaselineCompleter = nil, nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	run(append([]string{"-scenario", scenario, "-out", dir, "-judge-at", "extra", "-judge-pairwise-max", "2"}, liveFlags...), &out, &errb)
	raw, err := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if err != nil || json.Unmarshal(raw, &b) != nil || len(b.Judge) != 1 {
		t.Fatalf("runs.json %v; stderr %q", err, errb.String())
	}
	if len(b.Judge[0].Checkpoints) != 0 || bc.calls != 2 {
		t.Fatalf("judged %d checkpoints, %d baselines", len(b.Judge[0].Checkpoints), bc.calls)
	}
}

// -judge-quote prices every judge and baseline call the run would make and
// makes none: no key is read and no completer is built.
func TestJudgeQuotePricesEveryCallAndMakesNone(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) {
		t.Fatal("a quote built the judge")
		return nil, nil
	}
	BaselineCompleter = func(triage.Rates, string) (wire.Completer, error) {
		t.Fatal("a quote built the baseline")
		return nil, nil
	}
	defer func() { JudgeCompleter, BaselineCompleter = nil, nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	run(append([]string{"-scenario", scenario, "-out", dir, "-judge-quote"}, liveFlags...), &out, &errb)
	raw, err := os.ReadFile(filepath.Join(dir, "quote.json"))
	var q Quote
	if err != nil || json.Unmarshal(raw, &q) != nil {
		t.Fatalf("quote.json %v; stdout %q stderr %q", err, out.String(), errb.String())
	}
	if q.JudgeCalls < 10 || q.JudgeUSD <= 0 || q.BaselineCalls != 5 || q.BaselineUSD <= 0 || !strings.Contains(out.String(), "quote:") {
		t.Fatalf("quote %+v, stdout %q", q, out.String())
	}
}

// A quote makes no paid call, so it refuses -live-triage (whose triage
// calls are paid), and a quote that stops early is not a price: it fails.
func TestAQuoteMakesNoPaidCallAndAPartialQuoteFails(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(append([]string{"-scenario", scenario, "-out", t.TempDir(), "-judge-quote", "-live-triage"}, liveFlags...), &out, &errb); code != 2 {
		t.Fatalf("quote with -live-triage: code %d stderr %q", code, errb.String())
	}
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	out.Reset()
	errb.Reset()
	code := run(append([]string{"-scenario", scenario, "-out", t.TempDir(), "-judge-quote", "-spend-cap", "0.0001"}, liveFlags...), &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "spend cap") {
		t.Fatalf("a quote stopped by the cap: code %d stdout %q stderr %q", code, out.String(), errb.String())
	}
}

// -spend-cap stops the judge and the baseline before a call whose quote
// would pass it: what was spent stays under the cap.
func TestTheSpendCapStopsBeforeACallThatWouldPassIt(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	jc := &scriptedJudge{served: "vendor/judge-a"}
	bc := &scriptedBaseline{}
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) { return jc, nil }
	BaselineCompleter = func(triage.Rates, string) (wire.Completer, error) { return bc, nil }
	defer func() { JudgeCompleter, BaselineCompleter = nil, nil }()
	var out, errb bytes.Buffer
	code := run(append([]string{"-scenario", scenario, "-out", t.TempDir(), "-spend-cap", "0.02"}, liveFlags...), &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "spend cap") {
		t.Fatalf("code %d stderr %q", code, errb.String())
	}
	if spent := float64(jc.calls)*0.001 + float64(bc.calls)*0.0001; jc.calls == 0 || spent > 0.02 {
		t.Fatalf("judge calls %d, baseline calls %d: US$%.4f against a US$0.02 cap", jc.calls, bc.calls, spent)
	}
}

// A judge call served by another model stops the run, whatever was asked.
func TestAJudgeServedByAnotherModelStopsTheRun(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	jc := &scriptedJudge{served: "vendor/judge-b"}
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) { return jc, nil }
	BaselineCompleter = func(triage.Rates, string) (wire.Completer, error) { return &scriptedBaseline{}, nil }
	defer func() { JudgeCompleter, BaselineCompleter = nil, nil }()
	var out, errb bytes.Buffer
	code := run(append([]string{"-scenario", scenario, "-out", t.TempDir()}, liveFlags...), &out, &errb)
	if code != 1 || jc.calls != 1 || !strings.Contains(errb.String(), "no fallback") {
		t.Fatalf("code %d calls %d stderr %q", code, jc.calls, errb.String())
	}
}
