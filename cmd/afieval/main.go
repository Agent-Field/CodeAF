// Command afieval runs Afi's brain over a synthetic scenario and scores it
// (AFI-EVAL.md layers A–C): invariants, decisions against the oracles, the
// brain-like traits and, with -live, the judge. It writes report.md and
// runs.json to -out.
//
//	afieval -scenario internal/afibrain/eval/testdata/scenarios/dot-week.jsonl -runs 3 -live -out ~/work/afi-eval/2026-12-02
//
// Three seams: RunFunc is wired (replay.go: run.RunReplay with a snapshot
// after every step and at every oracle, filling eval.Run). JudgeCompleter
// (OpenRouter on the judge model, reporting the served model id) and
// BaselineCompleter (Afi's own completer on deepseek/deepseek-v4.1-flash)
// stay nil, so -live refuses and the cassette run makes no model call. Fixtures are synthetic; this
// command never reads real mail.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// RunOptions is one replay request.
type RunOptions struct {
	Index int
	Live  bool // live triage on the flash model; otherwise the recorded cassette
	// Path is the scenario file being replayed.
	Path string
}

// RunFunc replays a scenario once and returns its snapshots: replayRun
// (run.RunReplay on the recorded triage), set in replay.go.
var RunFunc func(ctx context.Context, sc *eval.Scenario, opts RunOptions) (eval.Run, error)

// JudgeCompleter builds the judge's completer for a model (OpenRouter,
// temperature, seed and structured output passed through; served model id
// returned). nil until the integrator sets it.
var JudgeCompleter func(model string) (eval.JudgeCompleter, error)

// BaselineCompleter builds the baseline's completer on Afi's model; -live
// needs it, since the gate requires Afi to beat the baseline.
var BaselineCompleter func() (wire.Completer, error)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("afieval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("scenario", "", "scenario JSONL file, or a name in "+scenariosDir+" (dot-week)")
	runs := fs.Int("runs", 1, "replays of the scenario")
	live := fs.Bool("live", false, "live triage on the flash model and the judge (layer B + C); default is the cassette (layer A)")
	out := fs.String("out", "", "output directory (default ~/work/afi-eval/<date>)")
	judgeModel := fs.String("judge-model", eval.JudgeModel, "the judge's model; every call is verified against it")
	seed := fs.Int64("seed", 1, "the judge's seed and A/B shuffle seed")
	judgeBudget := fs.Float64("judge-budget", 2.0, "USD cap on judge calls per run (0: none)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *path == "" || *runs < 1 {
		fmt.Fprintln(stderr, "afieval: -scenario is required and -runs must be at least 1")
		return 2
	}
	*path = scenarioPath(*path, scenariosDir)
	sc, err := eval.LoadScenario(*path)
	if err == nil {
		err = sc.Validate()
	}
	if err != nil {
		fmt.Fprintln(stderr, "afieval:", err)
		return 2
	}
	if RunFunc == nil {
		fmt.Fprintln(stderr, "afieval: no runner is wired (RunFunc is nil). The integrator sets RunFunc to run.RunReplay's adapter; nothing was run.")
		return 2
	}
	var judge eval.JudgeCompleter
	var base wire.Completer
	if *live {
		if JudgeCompleter == nil {
			fmt.Fprintln(stderr, "afieval: -live needs the judge (JudgeCompleter is nil); nothing was run.")
			return 2
		}
		if BaselineCompleter == nil {
			fmt.Fprintln(stderr, "afieval: -live needs the baseline on Afi's model (BaselineCompleter is nil) for the 80% gate; nothing was run.")
			return 2
		}
		if judge, err = JudgeCompleter(*judgeModel); err != nil {
			fmt.Fprintln(stderr, "afieval: judge:", err)
			return 2
		}
		if base, err = BaselineCompleter(); err != nil {
			fmt.Fprintln(stderr, "afieval: baseline:", err)
			return 2
		}
	}
	dir := *out
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(stderr, "afieval:", err)
			return 2
		}
		dir = filepath.Join(home, "work", "afi-eval", time.Now().Format("2006-01-02"))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(stderr, "afieval:", err)
		return 2
	}

	ctx := context.Background()
	var all []eval.Run
	var judged []eval.JudgeRun
	var stop error
	for i := 0; i < *runs && stop == nil; i++ {
		r, err := RunFunc(ctx, sc, RunOptions{Index: i, Live: *live, Path: *path})
		if err != nil {
			fmt.Fprintf(stderr, "afieval: run %d: %v\n", i, err)
			return 1
		}
		r.Index, r.Scenario, r.ScenarioName, r.Live = i, sc, sc.Name, *live
		all = append(all, r)
		if judge == nil {
			continue
		}
		j := eval.NewJudge(judge, *seed+int64(i))
		j.Model, j.BudgetUSD = *judgeModel, *judgeBudget
		jr, err := eval.RunJudge(ctx, j, base, r)
		judged = append(judged, jr)
		if err != nil {
			stop = fmt.Errorf("run %d: %w", i, err)
		}
	}
	bundle := eval.Score(all, judged...)
	report := eval.Report(all, judged...)
	if stop != nil {
		report = fmt.Sprintf("> **Stopped:** %v\n\n", stop) + report
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "runs.json"), raw, 0o644)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "report.md"), []byte(report), 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, "afieval:", err)
		return 1
	}
	fmt.Fprintf(stdout, "afieval: %s, %d run(s), gate %s; wrote %s\n", sc.Name, len(all), passWord(bundle.Gate && stop == nil), dir)
	if stop != nil {
		fmt.Fprintln(stderr, "afieval: stopped:", stop)
		if errors.Is(stop, eval.ErrJudgeModelMismatch) {
			fmt.Fprintln(stderr, "afieval: the judge was served by another model; there is no fallback.")
		}
		return 1
	}
	if !bundle.Gate {
		return 1
	}
	return 0
}

func passWord(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}
