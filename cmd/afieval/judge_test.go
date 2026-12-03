package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// testKey stands in for a provider key; it must never surface in an error.
var testKey = "sk-or-v1-" + strings.Repeat("0123456789abcdef", 4)

var judgeCfg = eval.JudgeConfig{Model: "vendor/judge-a", InputPerMUSD: 1, OutputPerMUSD: 3, BaselineModel: "vendor/model-a"}

// The judge's adapter asks for exactly the judge model at temperature 0
// with the run's seed and a structured answer, lets the router neither fall
// back to another model nor drop a parameter it cannot serve, reports the
// model that served the call, and prices it at the configured listed rates.
func TestTheJudgeAsksForItsModelAtTemperatureZeroWithTheSeedAndNoFallback(t *testing.T) {
	var body map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"model":"vendor/judge-a","choices":[{"message":{"role":"assistant","content":"{\"winner\":\"A\",\"why\":\"x\"}"}}],"usage":{"prompt_tokens":1000,"completion_tokens":100}}`)
	}))
	defer srv.Close()
	j := routerJudge{cfg: judgeCfg, key: testKey, baseURL: srv.URL, http: srv.Client()}
	text, served, cost, err := j.Judge(context.Background(), eval.JudgeRequest{Key: "pairwise:baseline:0", Model: "vendor/judge-a",
		System: "sys", User: "usr", Schema: json.RawMessage(`{"type":"object"}`), MaxTokens: 150, Temperature: 0, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if text != `{"winner":"A","why":"x"}` || served != "vendor/judge-a" || cost < 0.0013-1e-12 || cost > 0.0013+1e-12 {
		t.Fatalf("text %q served %q cost %v", text, served, cost)
	}
	if auth != "Bearer "+testKey {
		t.Fatal("the key is not sent as the bearer token")
	}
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

// -judge-reasoning sets the judge's thinking: nothing by default, off, or
// the effort asked for.
func TestJudgeReasoningIsSentAsAsked(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"model":"vendor/judge-a","choices":[{"message":{"content":"{}"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	for mode, want := range map[string]string{"": "<nil>", "off": "map[enabled:false]", "low": "map[effort:low]", "256": "map[max_tokens:256]"} {
		j := routerJudge{cfg: judgeCfg, key: testKey, baseURL: srv.URL, http: srv.Client(), reasoning: mode}
		if _, _, _, err := j.Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", MaxTokens: 10}); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(body["reasoning"]); got != want {
			t.Errorf("%q: reasoning %s, want %s", mode, got, want)
		}
	}
}

// An empty answer says why: a thinking model can spend the whole output
// allowance before it answers.
func TestAnEmptyJudgeAnswerSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"model":"vendor/judge-a","choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"prompt_tokens":5,"completion_tokens":600,"completion_tokens_details":{"reasoning_tokens":600}}}`)
	}))
	defer srv.Close()
	j := routerJudge{cfg: judgeCfg, key: testKey, baseURL: srv.URL, http: srv.Client()}
	_, served, cost, err := j.Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", MaxTokens: 600})
	if !errors.Is(err, eval.ErrJudgeAnswer) || !strings.Contains(err.Error(), "600 reasoning") || served != "vendor/judge-a" || cost <= 0 {
		t.Fatalf("err %v served %q cost %v", err, served, cost)
	}
}

// A refused call says why without ever echoing the key.
func TestAJudgeErrorNeverCarriesTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key `+testKey+`"}}`)
	}))
	defer srv.Close()
	j := routerJudge{cfg: judgeCfg, key: testKey, baseURL: srv.URL, http: srv.Client()}
	_, _, _, err := j.Judge(context.Background(), eval.JudgeRequest{Model: "vendor/judge-a", System: "s", User: "u", MaxTokens: 10})
	if err == nil || strings.Contains(err.Error(), testKey) || !strings.Contains(err.Error(), "400") {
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
