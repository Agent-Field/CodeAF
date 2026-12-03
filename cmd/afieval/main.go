// Command afieval runs Afi's brain over a synthetic scenario and scores it
// (AFI-EVAL.md layers A–C): invariants, decisions against the oracles, the
// brain-like traits and, with -live, the judge. It writes report.md and
// runs.json to -out.
//
//	afieval -scenario dot-week -runs 3 -afi-model <vendor/model> -afi-in-per-m <usd> -afi-out-per-m <usd> \
//	    -live -judge-model <vendor/judge> -judge-in-per-m <usd> -judge-out-per-m <usd> -approved-judge <vendor/judge> -out <dir>
//
// Every model id and price comes from these flags and is recorded in the
// report; the build names none. -afi-model and its prices price the replay's
// triage spend (without them the recorded answers report model "recorded"
// and cost nothing); -live needs -afi-model (the baseline runs on it), the
// judge's model and its listed price. -approved-judge is the owner-approved
// judge; the report warns when the judge is another model or none is given.
//
// Three seams: RunFunc is wired (replay.go: run.RunReplay with a snapshot
// after every step and at every oracle, filling eval.Run). JudgeCompleter
// (OpenRouter on the judge model, reporting the served model id) and
// BaselineCompleter (Afi's own completer on -afi-model) stay nil, so -live
// refuses and the cassette run makes no model call. Fixtures are synthetic;
// this command never reads real mail.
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
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// RunOptions is one replay request.
type RunOptions struct {
	Index int
	Live  bool // live triage on Afi's model; otherwise the recorded cassette
	// Path is the scenario file being replayed.
	Path string
	// Rates price the replay's triage (-afi-model and its prices); zero
	// replays as a recording.
	Rates triage.Rates
	// LiveTriage, with -live-triage, triages every kept signal on Afi's
	// model instead of the recorded answers.
	LiveTriage triage.Completer
	// LiveExport is where the live run's answers are written back into the
	// scenario (run.ReplayOptions.LiveExport); "" writes none.
	LiveExport string
}

// RunFunc replays a scenario once and returns its snapshots: replayRun
// (run.RunReplay on the recorded triage), set in replay.go.
var RunFunc func(ctx context.Context, sc *eval.Scenario, opts RunOptions) (eval.Run, error)

// JudgeCompleter builds the judge's completer for a model (OpenRouter,
// temperature, seed and structured output passed through; served model id
// returned). nil until the integrator sets it.
var JudgeCompleter func(model string) (eval.JudgeCompleter, error)

// BaselineCompleter builds the baseline's completer on Afi's model
// (-afi-model); -live needs it, since the gate requires Afi to beat the
// baseline.
var BaselineCompleter func(model string) (wire.Completer, error)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("afieval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("scenario", "", "scenario JSONL file, or a name in "+scenariosDir+" (dot-week)")
	runs := fs.Int("runs", 1, "replays of the scenario")
	live := fs.Bool("live", false, "live triage on Afi's model and the judge (layer B + C); default is the cassette (layer A)")
	out := fs.String("out", "", "output directory (default ~/work/afi-eval/<date>)")
	judgeModel := fs.String("judge-model", "", "the judge's model, required with -live; every call is verified against it")
	judgeIn := fs.Float64("judge-in-per-m", 0, "the judge model's listed input price, USD per million tokens (-live)")
	judgeOut := fs.Float64("judge-out-per-m", 0, "the judge model's listed output price, USD per million tokens (-live)")
	approved := fs.String("approved-judge", "", "the owner-approved judge model; the report warns when the judge is another")
	afiModel := fs.String("afi-model", "", "the model Afi's roles and the baseline run on; required with -live")
	afiIn := fs.Float64("afi-in-per-m", 0, "Afi's model's input price, USD per million tokens (prices the replay's triage)")
	afiOut := fs.Float64("afi-out-per-m", 0, "Afi's model's output price, USD per million tokens (prices the replay's triage)")
	seed := fs.Int64("seed", 1, "the judge's seed and A/B shuffle seed")
	judgeBudget := fs.Float64("judge-budget", 2.0, "USD cap on judge calls per run (0: none)")
	liveTriage := fs.Bool("live-triage", false, "triage every kept signal live on -afi-model at its prices, scored by the same oracles (layer B, no judge)")
	keyProfile := fs.String("key-profile", "", "with -live-triage: the profile directory whose config holds the provider key (read only; default the state root's profile)")
	liveCap := fs.Float64("live-cap", 0.5, "with -live-triage: USD cap on live triage calls for this invocation (0: none)")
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
	// A missing model is named before its prices are checked.
	if *live && *afiModel == "" {
		fmt.Fprintln(stderr, "afieval: -live needs -afi-model, the model the baseline runs on")
		return 2
	}
	var rates triage.Rates
	if *afiModel != "" || *afiIn != 0 || *afiOut != 0 {
		rates = triage.Rates{Model: *afiModel, InPerM: *afiIn, OutPerM: *afiOut}
		if !rates.Known() {
			fmt.Fprintln(stderr, "afieval: -afi-model needs its prices (-afi-out-per-m above 0, -afi-in-per-m at least 0); an unknown price is never counted as free")
			return 2
		}
	}
	var meter *liveMeter
	if *liveTriage {
		if *live {
			fmt.Fprintln(stderr, "afieval: -live-triage is layer B alone; -live already triages live with the judge")
			return 2
		}
		if *afiModel == "" {
			fmt.Fprintln(stderr, "afieval: -live-triage needs -afi-model and its prices")
			return 2
		}
		c, err := LiveTriage(rates, *keyProfile)
		if err != nil {
			fmt.Fprintln(stderr, "afieval:", err)
			return 2
		}
		meter = newLiveMeter(c, *afiModel, *liveCap)
	}
	cfg := eval.JudgeConfig{Model: *judgeModel, ApprovedModel: *approved, InputPerMUSD: *judgeIn, OutputPerMUSD: *judgeOut, BaselineModel: *afiModel}
	var judge eval.JudgeCompleter
	var base wire.Completer
	if *live {
		if err := cfg.Validate(); err != nil {
			fmt.Fprintln(stderr, "afieval: -live needs -judge-model, -judge-in-per-m and -judge-out-per-m:", err)
			return 2
		}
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
		if base, err = BaselineCompleter(*afiModel); err != nil {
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
		ro := RunOptions{Index: i, Live: *live, Path: *path, Rates: rates}
		if meter != nil {
			ro.LiveTriage = meter
			ro.LiveExport = filepath.Join(dir, fmt.Sprintf("live-%d.jsonl", i))
		}
		r, err := RunFunc(ctx, sc, ro)
		if meter != nil {
			s := meter.summary()
			fmt.Fprintln(stdout, s.line())
			if werr := writeLiveSummary(dir, s); werr != nil {
				fmt.Fprintln(stderr, "afieval:", werr)
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "afieval: run %d: %v\n", i, err)
			return 1
		}
		r.Index, r.Scenario, r.ScenarioName, r.Live = i, sc, sc.Name, *live || meter != nil
		all = append(all, r)
		if judge == nil {
			continue
		}
		j, err := eval.NewJudge(judge, cfg, *seed+int64(i))
		if err != nil {
			fmt.Fprintln(stderr, "afieval: judge:", err)
			return 2
		}
		j.BudgetUSD = *judgeBudget
		jr, err := eval.RunJudge(ctx, j, base, r)
		judged = append(judged, jr)
		if err != nil {
			stop = fmt.Errorf("run %d: %w", i, err)
		}
	}
	bundle := eval.Score(all, judged...)
	report := eval.Report(all, judged...)
	if !*live {
		// The cassette is recorded triage: every replay must match the first.
		if bundle.Diverged = eval.Diverged(bundle); len(bundle.Diverged) > 0 {
			bundle.Gate = false
			why := fmt.Sprintf("the replay is not deterministic: run(s) %v differ from run 0", bundle.Diverged)
			report = fmt.Sprintf("> **FAIL:** %s\n\n", why) + report
			fmt.Fprintln(stderr, "afieval:", why)
		}
	}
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
