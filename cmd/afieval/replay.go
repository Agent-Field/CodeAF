package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
	afirun "github.com/Agent-Field/codeaf/internal/afibrain/run"
)

// scenariosDir is where a bare scenario name is looked up, from the repo root.
const scenariosDir = "internal/afibrain/eval/testdata/scenarios"

// errLiveTriage: live triage on Afi's model is layer B, which needs the
// host's model route; the cassette run never calls a model.
var errLiveTriage = errors.New("live triage is not wired in afieval; run the cassette (no -live) or the host's live replay")

func init() { RunFunc = replayRun }

// replayRun is RunFunc: run.RunReplay over the scenario's file on its
// recorded triage (the cassette beside it, else the recorded answers in the
// file), in the scenario's zone and cap, priced at opts.Rates, filling an
// eval.Run.
func replayRun(ctx context.Context, sc *eval.Scenario, opts RunOptions) (eval.Run, error) {
	if opts.Live {
		return eval.Run{}, errLiveTriage
	}
	if opts.Path == "" {
		return eval.Run{}, errors.New("no scenario file to replay")
	}
	var r eval.Run
	cassette := strings.TrimSuffix(opts.Path, ".jsonl") + ".cassette.jsonl"
	_, err := afirun.RunReplay(ctx, opts.Path, cassette, afirun.ReplayOptions{Loc: sc.Loc(), CapUSD: sc.Meta.CapUSD, QuietHours: quietHours(sc), Rates: opts.Rates, Eval: &r,
		Live: opts.LiveTriage, LiveExport: opts.LiveExport})
	return r, err
}

// scenarioPath finds a scenario: a path as given, else a bare name
// ("dot-week") in dir.
func scenarioPath(name, dir string) string {
	if _, err := os.Stat(name); err == nil || strings.ContainsRune(name, filepath.Separator) {
		return name
	}
	return filepath.Join(dir, strings.TrimSuffix(name, ".jsonl")+".jsonl")
}

// quietHours are the scenario person's quiet hours.
func quietHours(sc *eval.Scenario) policy.Window {
	start, end := sc.QuietHours()
	return policy.Window{StartHour: start, EndHour: end}
}
