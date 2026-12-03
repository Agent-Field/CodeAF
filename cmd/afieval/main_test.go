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
		if opts.Live {
			t.Fatal("cassette by default")
		}
		return eval.Run{Model: eval.AfiModel}, nil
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

func TestLiveNeedsTheJudgeCompleterAndTheJudgeModelFlag(t *testing.T) {
	RunFunc = func(context.Context, *eval.Scenario, RunOptions) (eval.Run, error) { return eval.Run{}, nil }
	defer func() { RunFunc = nil }()
	JudgeCompleter = nil
	var out, errb bytes.Buffer
	if code := run([]string{"-scenario", scenario, "-live", "-out", t.TempDir()}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "JudgeCompleter") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
	JudgeCompleter = func(model string) (eval.JudgeCompleter, error) { return nil, nil }
	defer func() { JudgeCompleter = nil }()
	if code := run([]string{"-scenario", scenario, "-live", "-out", t.TempDir()}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "BaselineCompleter") {
		t.Fatalf("live needs the baseline for the 80%% gate: code %d, stderr %q", code, errb.String())
	}
	BaselineCompleter = func() (wire.Completer, error) { return nil, nil }
	defer func() { BaselineCompleter = nil }()
	var asked string
	JudgeCompleter = func(model string) (eval.JudgeCompleter, error) { asked = model; return nil, os.ErrInvalid }
	run([]string{"-scenario", scenario, "-live", "-out", t.TempDir()}, &out, &errb)
	if asked != "amazon/ergo-1.0" {
		t.Fatalf("the default judge model is amazon/ergo-1.0, got %q", asked)
	}
}

// The wired runner replays a scenario on its recorded triage (no model
// call) and the Dot week passes the gate, as the replay gate does.
func TestTheWiredRunnerPassesTheDotWeekOnTheCassette(t *testing.T) {
	RunFunc = replayRun
	defer func() { RunFunc = nil }()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"-scenario", scenario, "-out", dir}, &out, &errb)
	md, _ := os.ReadFile(filepath.Join(dir, "report.md"))
	if code != 0 {
		t.Fatalf("code %d, stderr %q\n%s", code, errb.String(), md)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "runs.json"))
	var b eval.Bundle
	if err != nil || json.Unmarshal(raw, &b) != nil || len(b.Runs) != 1 || b.Runs[0].Model != "deepseek/deepseek-v4.1-flash" {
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
