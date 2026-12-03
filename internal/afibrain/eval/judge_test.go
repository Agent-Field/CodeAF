package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// testJudgeConfig is an invented judge at invented prices.
var testJudgeConfig = JudgeConfig{Model: "vendor/judge-a", ApprovedModel: "vendor/judge-a", InputPerMUSD: 1, OutputPerMUSD: 3, BaselineModel: "vendor/model-a"}

func mustJudge(t *testing.T, c JudgeCompleter, seed int64) *Judge {
	t.Helper()
	j, err := NewJudge(c, testJudgeConfig, seed)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// fakeJudge answers by request kind and records every request.
type fakeJudge struct {
	served string
	reqs   []JudgeRequest
	answer func(req JudgeRequest) string
}

func (f *fakeJudge) Judge(_ context.Context, req JudgeRequest) (string, string, float64, error) {
	f.reqs = append(f.reqs, req)
	served := f.served
	if served == "" {
		served = testJudgeConfig.Model
	}
	return f.answer(req), served, 0.001, nil
}

// servedNone answers without naming the model that served it, and an
// empty answer as the router does: ErrJudgeAnswer.
type servedNone struct{ f *fakeJudge }

func (s *servedNone) Judge(ctx context.Context, req JudgeRequest) (string, string, float64, error) {
	text, _, cost, err := s.f.Judge(ctx, req)
	if err == nil && text == "" {
		err = fmt.Errorf("%w: empty answer", ErrJudgeAnswer)
	}
	return text, "", cost, err
}

func checkpointAnswer(JudgeRequest) string {
	return `{"missed":["Uber expense question"],"noise":["Lumora offer"],"wrong":[],"voice":4,"trust":5}`
}

func TestEveryJudgeCallAsksForTheJudgeModelAtTemperatureZeroWithASeed(t *testing.T) {
	f := &fakeJudge{answer: checkpointAnswer}
	j := mustJudge(t, f, 7)
	r := cleanRun(t)
	res, err := j.JudgeCheckpoint(context.Background(), r.Scenario.Signals[:3], r.Checkpoints[0])
	if err != nil {
		t.Fatal(err)
	}
	if res.Voice != 4 || res.Trust != 5 || len(res.Missed) != 1 || res.ServedModel != testJudgeConfig.Model {
		t.Fatalf("result %+v", res)
	}
	req := f.reqs[0]
	if req.Model != testJudgeConfig.Model || req.Temperature != 0 || req.Seed != 7 || len(req.Schema) == 0 {
		t.Fatalf("request %+v", req)
	}
	if len(j.Calls) != 1 || j.Calls[0].ServedModel != testJudgeConfig.Model || j.Calls[0].QuoteUSD <= 0 {
		t.Fatalf("calls %+v", j.Calls)
	}
}

func TestAJudgeCallServedByAnotherModelAbortsTheRun(t *testing.T) {
	f := &fakeJudge{served: "vendor/judge-a-mini", answer: checkpointAnswer}
	j := mustJudge(t, f, 1)
	r := cleanRun(t)
	_, err := j.JudgeCheckpoint(context.Background(), r.Scenario.Signals, r.Checkpoints[0])
	if !errors.Is(err, ErrJudgeModelMismatch) || !strings.Contains(err.Error(), "vendor/judge-a-mini") {
		t.Fatalf("want ErrJudgeModelMismatch naming the served model, got %v", err)
	}
	if _, err := RunJudge(context.Background(), j, nil, r); !errors.Is(err, ErrJudgeModelMismatch) {
		t.Fatalf("RunJudge must stop on a mismatch, got %v", err)
	}
	if n := len(f.reqs); n != 2 {
		t.Fatalf("no call after the mismatch: %d requests", n)
	}
	if j.Calls[len(j.Calls)-1].ServedModel != "vendor/judge-a-mini" {
		t.Fatal("the served id is recorded even when it is wrong")
	}
}

func TestTheJudgeNeverSeesTheOracleOrTheWordAfi(t *testing.T) {
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		if strings.Contains(req.Key, "pairwise") || strings.Contains(req.Key, "tone-ab") {
			return `{"winner":"A","why":"clearer"}`
		}
		if strings.Contains(req.Key, "tone") {
			return `{"chief_of_staff":4,"leads_with_decision":4,"human":5,"not_verbose":4,"no_repetition":5}`
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 3)
	r := cleanRun(t)
	base := &fakeBase{text: "Here is your inbox summary."}
	if _, err := RunJudge(context.Background(), j, base, r); err != nil {
		t.Fatal(err)
	}
	for _, req := range f.reqs {
		all := req.System + "\n" + req.User
		for _, bad := range []string{"Afi", "oracle", "needs_you", "must_not_show", "ping_ok", "thread_truth", "invoice\"", "\"trip"} {
			if strings.Contains(all, bad) {
				t.Fatalf("%s prompt contains %q:\n%s", req.Key, bad, all)
			}
		}
	}
	if !strings.Contains(base.last.User, "Booking") || base.last.System == judgeSystem {
		t.Fatal("the baseline gets the raw signals and its own plain prompt")
	}
}

type fakeBase struct {
	text string
	last wire.TextRequest
}

func (b *fakeBase) Text(_ context.Context, req wire.TextRequest) (string, float64, error) {
	b.last = req
	return b.text, 0.0002, nil
}

func TestPairwiseShufflesWithASeedAndRecordsWhichSideWasAfi(t *testing.T) {
	// The judge always picks the side that holds the marker.
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		a := req.User[strings.Index(req.User, "=== A ==="):strings.Index(req.User, "=== B ===")]
		if strings.Contains(a, "MARKER") {
			return `{"winner":"A","why":"x"}`
		}
		return `{"winner":"B","why":"x"}`
	}}
	j := mustJudge(t, f, 42)
	sides := map[string]int{}
	for i := 0; i < 20; i++ {
		res, err := j.Pairwise(context.Background(), nil, "MARKER view", "plain summary")
		if err != nil {
			t.Fatal(err)
		}
		sides[res.AfiSide]++
		if !res.AfiWins || res.Winner != res.AfiSide {
			t.Fatalf("the marked view is Afi's and won: %+v", res)
		}
	}
	if sides["A"] == 0 || sides["B"] == 0 {
		t.Fatalf("both orders must occur: %v", sides)
	}
	again := mustJudge(t, &fakeJudge{answer: f.answer}, 42)
	j2 := mustJudge(t, &fakeJudge{answer: f.answer}, 42)
	for i := 0; i < 5; i++ {
		a, _ := again.Pairwise(context.Background(), nil, "MARKER", "x")
		b, _ := j2.Pairwise(context.Background(), nil, "MARKER", "x")
		if a.AfiSide != b.AfiSide {
			t.Fatal("the same seed gives the same order")
		}
	}
}

func TestMatchJudgeCountsMissesAndNoiseAgainstTheOracle(t *testing.T) {
	sc, err := LoadScenario("testdata/scenarios/dot-week.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var day3 Oracle
	for _, o := range sc.Oracles {
		if o.Name == "day 3: calm" {
			day3 = o
		}
	}
	m := MatchJudge(JudgeResult{
		Missed: []string{"The Northwind RFP status", "Your dentist appointment"},
		Noise:  []string{"The Lumora Cyber Monday offer", "Uber C$23.40 still open", "The Air Canada refund"},
		Wrong:  []string{"Boston trip shows the old 2:57 PM flight"},
	}, day3)
	if len(m.Misses) != 1 || m.Misses[0].Key != "rfp:northwind" {
		t.Fatalf("misses %+v", m.Misses)
	}
	if len(m.Noise) != 2 || m.Noise[0].Key != "offer:lumora-cm" || m.Noise[1].Key != "expense:uber-1129" {
		t.Fatalf("noise %+v", m.Noise)
	}
	if len(m.Disagree) != 1 || m.Disagree[0].Key != "refund:QXZ7KP" {
		t.Fatalf("the oracle wants the refund shown: %+v", m.Disagree)
	}
	if len(m.Wrong) != 1 || m.Wrong[0].Key != "booking:QXZ7KP" {
		t.Fatalf("wrong %+v", m.Wrong)
	}
	if strings.Join(m.Unmatched, ",") != "Your dentist appointment" {
		t.Fatalf("unmatched %v", m.Unmatched)
	}
}

func TestToneVariantsAreDeterministicTemplatesFromTheSnapshot(t *testing.T) {
	r := cleanRun(t)
	cp := r.Checkpoints[1]
	terse, verbose := ToneVariants(cp, []string{"t1"})
	t2, v2 := ToneVariants(cp, []string{"t1"})
	if terse != t2 || verbose != v2 {
		t.Fatal("variants must be deterministic")
	}
	if !strings.Contains(terse, "AC342 Sun 29 Nov 4:20 PM.") || strings.Contains(terse, "2:57") {
		t.Fatalf("terse is bare current fragments: %q", terse)
	}
	if !strings.Contains(verbose, "AC 7xx Sun 29 Nov 2:57 PM") || !strings.Contains(verbose, "As I mentioned") {
		t.Fatalf("verbose recaps what you already know: %q", verbose)
	}
}

// ThinkTokens widens every call's output allowance for a judge that thinks
// before it answers, and the quote prices the wider allowance.
func TestThinkTokensWidenEveryCallAndItsQuote(t *testing.T) {
	f := &fakeJudge{answer: checkpointAnswer}
	j := mustJudge(t, f, 7)
	j.ThinkTokens = 500
	j.BudgetUSD = 1e-9
	r := cleanRun(t)
	if _, err := j.JudgeCheckpoint(context.Background(), r.Scenario.Signals[:3], r.Checkpoints[0]); !errors.Is(err, ErrJudgeBudget) || len(f.reqs) != 0 {
		t.Fatalf("over a tiny budget: %v", err)
	}
	j.BudgetUSD = 0
	if _, err := j.JudgeCheckpoint(context.Background(), r.Scenario.Signals[:3], r.Checkpoints[0]); err != nil {
		t.Fatal(err)
	}
	if f.reqs[0].MaxTokens != 1100 || j.Calls[0].QuoteUSD < testJudgeConfig.Cost(0, 1100) || j.Setup().ThinkTokens != 500 {
		t.Fatalf("max tokens %d, quote %v, setup %+v", f.reqs[0].MaxTokens, j.Calls[0].QuoteUSD, j.Setup())
	}
}

// Only limits the rubric to the named checkpoints, and PairwiseMax spreads
// that many baseline comparisons evenly over every oracle checkpoint.
func TestOnlyAndPairwiseMaxChooseTheMomentsJudged(t *testing.T) {
	calls := map[string]int{}
	var asked []string
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		kind := strings.SplitN(req.Key, ":", 2)[0]
		calls[kind]++
		asked = append(asked, req.Key)
		switch kind {
		case "pairwise", "tone-ab":
			return `{"winner":"A","why":"x"}`
		case "tone":
			return `{"chief_of_staff":5,"leads_with_decision":4,"human":5,"not_verbose":4,"no_repetition":5}`
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 9)
	r := cleanRun(t)
	second := r.Scenario.Oracles[1].Name
	j.Only, j.PairwiseMax, j.ToneMax = map[string]bool{second: true}, 1, 1
	jr, err := RunJudge(context.Background(), j, &fakeBase{text: "summary"}, r)
	if err != nil {
		t.Fatal(err)
	}
	if calls["checkpoint"] != 1 || len(jr.Checkpoints) != 1 || jr.Checkpoints[0].Name != second || calls["pairwise"] != 1 {
		t.Fatalf("calls %v, judged %+v, asked %v", calls, jr.Checkpoints, asked)
	}
}

// An unusable answer (cut off while thinking, or not the rubric's JSON)
// skips that one call and the run goes on; it is recorded. A call served by
// another model still stops the run, even when its answer was unusable.
func TestAnUnusableAnswerIsSkippedAndRecorded(t *testing.T) {
	n := 0
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		kind := strings.SplitN(req.Key, ":", 2)[0]
		switch kind {
		case "pairwise", "tone-ab":
			return `{"winner":"A","why":"x"}`
		case "tone":
			return `{"chief_of_staff":5,"leads_with_decision":4,"human":5,"not_verbose":4,"no_repetition":5}`
		}
		n++
		if n == 1 {
			return ""
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 9)
	jr, err := RunJudge(context.Background(), j, &fakeBase{text: "summary"}, cleanRun(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(jr.Checkpoints) != 1 || len(jr.Skipped) != 1 || !strings.HasPrefix(jr.Skipped[0].Key, "checkpoint:") {
		t.Fatalf("judged %d, skipped %+v", len(jr.Checkpoints), jr.Skipped)
	}
	bad := &fakeJudge{served: "vendor/other", answer: func(JudgeRequest) string { return "" }}
	if _, err := RunJudge(context.Background(), mustJudge(t, bad, 9), nil, cleanRun(t)); !errors.Is(err, ErrJudgeModelMismatch) {
		t.Fatalf("an unusable answer from another model: %v", err)
	}
	anon := &fakeJudge{answer: func(JudgeRequest) string { return "" }}
	anonymous := mustJudge(t, &servedNone{anon}, 9)
	if _, err := RunJudge(context.Background(), anonymous, nil, cleanRun(t)); !errors.Is(err, ErrJudgeModelMismatch) {
		t.Fatalf("an unusable answer that names no model: %v", err)
	}
}

// ToneMax judges the tone of at most that many messages, spread evenly over
// the run, and records how many there were.
func TestToneMaxJudgesAnEvenSampleOfTheMessages(t *testing.T) {
	calls := map[string]int{}
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		kind := strings.SplitN(req.Key, ":", 2)[0]
		calls[kind]++
		switch kind {
		case "pairwise", "tone-ab":
			return `{"winner":"A","why":"x"}`
		case "tone":
			return `{"chief_of_staff":5,"leads_with_decision":4,"human":5,"not_verbose":4,"no_repetition":5}`
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 9)
	j.ToneMax = 1
	jr, err := RunJudge(context.Background(), j, &fakeBase{text: "summary"}, cleanRun(t))
	if err != nil {
		t.Fatal(err)
	}
	if calls["tone"] != 1 || calls["tone-ab"] != 2 || len(jr.Tone) != 1 || jr.Spoken != 2 {
		t.Fatalf("calls %v, tone %d of %d", calls, len(jr.Tone), jr.Spoken)
	}
}

func TestRunJudgeScoresToneAndBothPairwiseVariants(t *testing.T) {
	calls := map[string]int{}
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		kind := strings.SplitN(req.Key, ":", 2)[0]
		calls[kind]++
		switch kind {
		case "pairwise", "tone-ab":
			return `{"winner":"A","why":"x"}`
		case "tone":
			return `{"chief_of_staff":5,"leads_with_decision":4,"human":5,"not_verbose":4,"no_repetition":5}`
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 9)
	r := cleanRun(t)
	jr, err := RunJudge(context.Background(), j, &fakeBase{text: "summary"}, r)
	if err != nil {
		t.Fatal(err)
	}
	// 2 checkpoints, 2 baselines; 2 prose messages, each toned and compared twice.
	if calls["checkpoint"] != 2 || calls["pairwise"] != 2 || calls["tone"] != 2 || calls["tone-ab"] != 4 {
		t.Fatalf("calls %v", calls)
	}
	if len(jr.Tone) != 2 || jr.Tone[0].Mean != 4.6 {
		t.Fatalf("tone %+v", jr.Tone)
	}
	s := Scores{}
	ApplyJudge(&s, jr)
	if s.WinBaseline == nil || s.WinTerse == nil || s.WinVerbose == nil {
		t.Fatalf("win rates %+v", s)
	}
	if jr.Setup.Model != testJudgeConfig.Model || !jr.Setup.Blinded || jr.Setup.Temperature != 0 || jr.CostUSD <= 0 || jr.BaselineCostUSD <= 0 {
		t.Fatalf("setup %+v cost %v", jr.Setup, jr.CostUSD)
	}
	b, _ := json.Marshal(jr)
	if !strings.Contains(string(b), `"servedModel":"`+testJudgeConfig.Model+`"`) {
		t.Fatal("runs.json records the served model per call")
	}
}

func TestJudgePricingIsTheConfiguredRates(t *testing.T) {
	if got := testJudgeConfig.Cost(1_000_000, 1_000_000); !near(got, 4) {
		t.Fatalf("$1/M in + $3/M out = 4, got %v", got)
	}
	j := mustJudge(t, nil, 1)
	if s := j.Setup(); s.Model != "vendor/judge-a" || s.InputPerMUSD != 1 || s.OutputPerMUSD != 3 || s.BaselineModel != "vendor/model-a" || s.ApprovedModel != "vendor/judge-a" {
		t.Fatalf("setup does not record the configuration: %+v", s)
	}
}

// A JUDGE IS CONFIGURED, NEVER DEFAULTED: no model, or no listed price,
// refuses before any call, and a baseline needs its model named.
func TestAJudgeWithoutItsModelOrPriceIsRefused(t *testing.T) {
	for name, cfg := range map[string]JudgeConfig{
		"no model":    {InputPerMUSD: 1, OutputPerMUSD: 3},
		"no price":    {Model: "vendor/judge-a"},
		"free output": {Model: "vendor/judge-a", InputPerMUSD: 1},
		"negative in": {Model: "vendor/judge-a", InputPerMUSD: -1, OutputPerMUSD: 3},
	} {
		if _, err := NewJudge(&fakeJudge{answer: checkpointAnswer}, cfg, 1); !errors.Is(err, ErrJudgeConfig) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	f := &fakeJudge{answer: checkpointAnswer}
	cfg := testJudgeConfig
	cfg.BaselineModel = ""
	j, err := NewJudge(f, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RunJudge(context.Background(), j, &fakeBase{text: "x"}, cleanRun(t)); !errors.Is(err, ErrJudgeConfig) || len(f.reqs) != 0 {
		t.Fatalf("a baseline on an unnamed model: %v, %d calls", err, len(f.reqs))
	}
}

var _ = ab.T

// PairwiseOnly re-judges Afi against the baseline and nothing else: no
// checkpoint rubric, no tone, no terse or verbose comparison.
func TestPairwiseOnlyComparesWithTheBaselineAndNothingElse(t *testing.T) {
	calls := map[string]int{}
	f := &fakeJudge{answer: func(req JudgeRequest) string {
		kind := strings.SplitN(req.Key, ":", 2)[0]
		calls[kind]++
		if kind == "pairwise" {
			return `{"winner":"A","why":"x"}`
		}
		return checkpointAnswer(req)
	}}
	j := mustJudge(t, f, 9)
	j.PairwiseOnly = true
	r := cleanRun(t)
	jr, err := RunJudge(context.Background(), j, &fakeBase{text: "summary"}, r)
	if err != nil {
		t.Fatal(err)
	}
	if calls["pairwise"] != len(r.Scenario.Oracles) || len(calls) != 1 || len(jr.Checkpoints) != 0 || len(jr.Tone) != 0 {
		t.Fatalf("calls %v, checkpoints %d, tone %d; want only %d baseline comparisons", calls, len(jr.Checkpoints), len(jr.Tone), len(r.Scenario.Oracles))
	}
	if _, n := WinRate(jr.Pairwise, PairBaseline); n != len(jr.Pairwise) {
		t.Fatalf("pairwise %+v: every comparison is with the baseline", jr.Pairwise)
	}
}
