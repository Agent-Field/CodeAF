package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

const scenario = "../../internal/afibrain/eval/testdata/scenarios/dot-week.jsonl"

func TestWithoutARunnerItSaysSoAndRunsNothing(t *testing.T) {
	RunFunc = nil
	var out, errb bytes.Buffer
	code := run([]string{"-scenario", scenario, "-out", t.TempDir()}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "RunFunc") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}

func TestItScoresEachRunAndWritesTheReportAndRunsJSON(t *testing.T) {
	var calls []int
	RunFunc = func(_ context.Context, sc *eval.Scenario, opts RunOptions) (eval.Run, error) {
		calls = append(calls, opts.Index)
		if opts.LiveTriage != nil {
			t.Fatal("cassette by default")
		}
		return eval.Run{Model: "vendor/model-a"}, nil
	}
	defer func() { RunFunc = nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"-scenario", scenario, "-runs", "2", "-out", dir}, &out, &errb)
	if code != 1 { // an empty run fails the gate: no checkpoints for the oracles
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	if len(calls) != 2 || calls[1] != 1 {
		t.Fatalf("runs %v", calls)
	}
	md, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || !strings.Contains(string(md), "# Afi eval: dot-week") || !strings.Contains(string(md), "Judge: not run") {
		t.Fatalf("report.md: %v\n%s", err, md)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if err != nil || json.Unmarshal(raw, &b) != nil || len(b.Runs) != 2 || b.Runs[1].ScenarioName != "dot-week" {
		t.Fatalf("runs.json: %v %+v", err, b.Runs)
	}
}

// liveFlags are a -live run's required flags, on invented models.
var liveFlags = []string{"-live", "-judge-model", "vendor/judge-a", "-judge-in-per-m", "1", "-judge-out-per-m", "3", "-afi-model", "vendor/model-a", "-afi-in-per-m", "0.05", "-afi-out-per-m", "0.5"}

func TestLiveNeedsItsModelsTheirPricesAndTheCompleters(t *testing.T) {
	RunFunc = func(context.Context, *eval.Scenario, RunOptions) (eval.Run, error) { return eval.Run{}, nil }
	defer func() { RunFunc = nil }()
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) {
		t.Fatal("a judge was built without its flags")
		return nil, nil
	}
	defer func() { JudgeCompleter = nil }()
	// No judge model has a default, and neither do its prices or Afi's model.
	for _, drop := range []string{"-judge-model", "-judge-in-per-m", "-judge-out-per-m", "-afi-model"} {
		var args []string
		for i := 0; i < len(liveFlags); i++ {
			if liveFlags[i] == drop {
				i++
				continue
			}
			args = append(args, liveFlags[i])
		}
		var out, errb bytes.Buffer
		if code := run(append([]string{"-scenario", scenario, "-out", t.TempDir()}, args...), &out, &errb); code != 2 || !strings.Contains(errb.String(), "-live needs") {
			t.Fatalf("without %s: code %d, stderr %q", drop, code, errb.String())
		}
	}
	JudgeCompleter, BaselineCompleter = nil, nil
	var out, errb bytes.Buffer
	if code := run(append([]string{"-scenario", scenario, "-out", t.TempDir()}, liveFlags...), &out, &errb); code != 2 || !strings.Contains(errb.String(), "JudgeCompleter") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	JudgeCompleter = func(eval.JudgeConfig, JudgeOptions) (eval.JudgeCompleter, error) { return nil, nil }
	if code := run(append([]string{"-scenario", scenario, "-out", t.TempDir()}, liveFlags...), &out, &errb); code != 2 || !strings.Contains(errb.String(), "BaselineCompleter") {
		t.Fatalf("live needs the baseline for the 80%% gate: code %d, stderr %q", code, errb.String())
	}
	var asked, baseModel string
	JudgeCompleter = func(cfg eval.JudgeConfig, _ JudgeOptions) (eval.JudgeCompleter, error) {
		asked = cfg.Model
		return nil, nil
	}
	BaselineCompleter = func(r triage.Rates, _ string) (wire.Completer, error) { baseModel = r.Model; return nil, os.ErrInvalid }
	defer func() { BaselineCompleter = nil }()
	run(append([]string{"-scenario", scenario, "-out", t.TempDir()}, liveFlags...), &out, &errb)
	if asked != "vendor/judge-a" || baseModel != "vendor/model-a" {
		t.Fatalf("the judge and the baseline are built on the flags' models: judge %q, baseline %q", asked, baseModel)
	}
}

// Afi's model without its prices is refused: a replay's spend is never
// counted as free under a named model.
func TestAfiModelNeedsItsPrices(t *testing.T) {
	RunFunc = func(context.Context, *eval.Scenario, RunOptions) (eval.Run, error) {
		t.Fatal("ran unpriced")
		return eval.Run{}, nil
	}
	defer func() { RunFunc = nil }()
	var out, errb bytes.Buffer
	if code := run([]string{"-scenario", scenario, "-out", t.TempDir(), "-afi-model", "vendor/model-a"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "-afi-in-per-m") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}

// The wired runner replays a scenario on its recorded triage (no model
// call), priced at the flags' rates, and the Dot week passes the gate, as
// the replay gate does.
func TestTheWiredRunnerPassesTheDotWeekOnTheCassette(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"-scenario", scenario, "-out", dir, "-afi-model", "vendor/model-a", "-afi-in-per-m", "0.05", "-afi-out-per-m", "0.5"}, &out, &errb)
	md, _ := os.ReadFile(filepath.Join(dir, "report.md"))
	if code != 0 {
		t.Fatalf("code %d, stderr %q\n%s", code, errb.String(), md)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if err != nil || json.Unmarshal(raw, &b) != nil || len(b.Runs) != 1 || b.Runs[0].Model != "vendor/model-a" || b.Runs[0].SpendUSD <= 0 {
		t.Fatalf("runs.json: %v", err)
	}
}

// A bare scenario name is found among the eval package's scenarios.
func TestABareScenarioNameIsFound(t *testing.T) {
	got := scenarioPath("dot-week", "../../internal/afibrain/eval/testdata/scenarios")
	if _, err := os.Stat(got); err != nil {
		t.Fatalf("dot-week resolved to %q: %v", got, err)
	}
}

// liveStub is a live model that answers every signal as noise and reports
// the model it was served by.
type liveStub struct{ served string }

func (l liveStub) Rates(context.Context) (triage.Rates, error) {
	return triage.Rates{Model: "vendor/model-a", InPerM: 0.05, OutPerM: 0.5}, nil
}

func (l liveStub) Complete(context.Context, triage.StructuredRequest) ([]byte, triage.Usage, error) {
	return []byte(`{"kind":"noise","needs_you":false,"noise":true,"importance":0,"topic":{"key":"","title":"","match":null},"facts":[],"confidence":0.9}`),
		triage.Usage{Model: l.served, InTokens: 10, OutTokens: 5, CostUSD: 0.001}, nil
}

// -live-triage replays on the live model at the flags' model and prices,
// records what it spent and which model served it, and stops when an
// answer comes from another model.
func TestLiveTriageRunsOnTheModelAndChecksWhoServedIt(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	var gotRates triage.Rates
	served := "vendor/model-a"
	LiveTriage = func(r triage.Rates, _ string) (triage.Completer, error) {
		gotRates = r
		return liveStub{served: served}, nil
	}
	flags := []string{"-scenario", scenario, "-live-triage", "-afi-model", "vendor/model-a", "-afi-in-per-m", "0.05", "-afi-out-per-m", "0.5"}
	dir := t.TempDir()
	var out, errb bytes.Buffer
	run(append(flags, "-out", dir), &out, &errb)
	if gotRates.Model != "vendor/model-a" || !strings.Contains(out.String(), "served vendor/model-a×") {
		t.Fatalf("rates %+v, stdout %q, stderr %q", gotRates, out.String(), errb.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "live.json"))
	var s LiveSummary
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Calls == 0 || s.SpendUSD <= 0 {
		t.Fatalf("live.json %v %+v", err, s)
	}
	served = "vendor/model-b"
	out.Reset()
	errb.Reset()
	if code := run(append(flags, "-out", t.TempDir()), &out, &errb); code != 1 || !strings.Contains(errb.String(), "another model") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	// Without Afi's model there is nothing to run live on.
	if code := run([]string{"-scenario", scenario, "-live-triage", "-out", t.TempDir()}, &out, &errb); code != 2 {
		t.Fatalf("code %d", code)
	}
}

// A cassette replay is deterministic: with -runs 2 a run that differs from
// the first beyond its minted ids fails the gate and says which.
func TestACassetteReplayThatDivergesFailsAndSaysWhich(t *testing.T) {
	RunFunc = func(_ context.Context, sc *eval.Scenario, opts RunOptions) (eval.Run, error) {
		return eval.Run{Model: "vendor/model-a", SpendUSD: float64(opts.Index)}, nil
	}
	defer func() { RunFunc = nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"-scenario", scenario, "-runs", "2", "-out", dir}, &out, &errb)
	md, _ := os.ReadFile(filepath.Join(dir, "report.md"))
	if code != 1 || !strings.Contains(errb.String(), "not deterministic") || !strings.Contains(string(md), "not deterministic") {
		t.Fatalf("code %d, stderr %q\n%s", code, errb.String(), md)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if json.Unmarshal(raw, &b) != nil || b.Gate || len(b.Diverged) != 1 || b.Diverged[0] != 1 {
		t.Fatalf("runs.json gate %v diverged %v", b.Gate, b.Diverged)
	}
}

// The wired runner replays the dot week twice to the same result.
func TestTheWiredRunnerReplaysTheDotWeekDeterministically(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	var out, errb bytes.Buffer
	if code := run([]string{"-scenario", scenario, "-runs", "2", "-out", t.TempDir()}, &out, &errb); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}
