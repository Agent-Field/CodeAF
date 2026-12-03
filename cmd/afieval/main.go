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
// -live judges the run (layer C) on the answers it replays: the recorded
// ones (a scenario's cassette, or a live run's exported answers) unless
// -live-triage triages live too. -judge-quote prices every judge and
// baseline call the run would make and makes none; -spend-cap caps what the
// judge and the baseline spend in one invocation.
//
// Three seams: RunFunc (replay.go: run.RunReplay with a snapshot after every
// step and at every oracle, filling eval.Run), JudgeCompleter (judge.go: the
// judge model on OpenRouter, reporting the served model id) and
// BaselineCompleter (judge.go: Afi's model through the host's provider). The
// cassette run makes no model call. Fixtures are synthetic; this command
// never reads real mail.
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

// JudgeCompleter builds the judge's completer for its configuration
// (OpenRouter on cfg.Model; temperature, seed and structured output passed
// through; served model id returned; priced at cfg's listed rates), with the
// key from the options' profile. Set in judge.go.
var JudgeCompleter func(cfg eval.JudgeConfig, o JudgeOptions) (eval.JudgeCompleter, error)

// BaselineCompleter builds the baseline's completer on Afi's model at its
// rates (-afi-model); -live needs it, since the gate requires Afi to beat
// the baseline. Set in judge.go.
var BaselineCompleter func(rates triage.Rates, keyProfile string) (wire.Completer, error)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("afieval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("scenario", "", "scenario JSONL file, or a name in "+scenariosDir+" (dot-week)")
	runs := fs.Int("runs", 1, "replays of the scenario")
	live := fs.Bool("live", false, "judge the run (layer C) and compare it with the baseline on Afi's model; the answers judged are the recorded ones unless -live-triage")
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
	keyProfile := fs.String("key-profile", "", "with -live-triage or -live: the profile directory whose config holds the provider key (read only; default the state root's profile)")
	quote := fs.Bool("judge-quote", false, "with -live: price every judge and baseline call the run would make, write quote.json, and make none")
	judgeReasoning := fs.String("judge-reasoning", "", "with -live: the judge's thinking: \"\" the model's default, \"off\", a number of thinking tokens, or an effort word sent as is")
	thinkTokens := fs.Int("judge-think-tokens", 0, "with -live: output tokens added to every judge call's allowance (and quote) for a judge model that thinks before it answers")
	judgeAt := fs.String("judge-at", "all", "with -live: the checkpoints the rubric judges: all, or extra (those where Needs you holds a row the oracle does not expect)")
	pairwiseMax := fs.Int("judge-pairwise-max", 0, "with -live: compare at most this many moments per run with the baseline, spread evenly (0: every checkpoint)")
	toneMax := fs.Int("judge-tone-max", 0, "with -live: judge the tone of at most this many messages per run, spread evenly (0: every message)")
	pairwiseOnly := fs.Bool("judge-pairwise-only", false, "with -live: compare Afi with the baseline only; no checkpoint rubric, no tone")
	spendCap := fs.Float64("spend-cap", 0, "with -live: USD cap on the judge's and the baseline's calls together for this invocation (0: none)")
	liveCap := fs.Float64("live-cap", 0.5, "with -live-triage: USD cap on live triage calls for this invocation (0: none)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *judgeAt != "all" && *judgeAt != "extra" {
		fmt.Fprintln(stderr, "afieval: -judge-at is all or extra")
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
	var spent *spend
	if *live {
		// The judge's listed prices have no default: an input price left
		// out is unknown, never free.
		given := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
		err := cfg.Validate()
		if err == nil && (!given["judge-in-per-m"] || !given["judge-out-per-m"]) {
			err = fmt.Errorf("%w: no listed price for %s", eval.ErrJudgeConfig, cfg.Model)
		}
		if err != nil {
			fmt.Fprintln(stderr, "afieval: -live needs -judge-model, -judge-in-per-m and -judge-out-per-m:", err)
			return 2
		}
		switch {
		case *quote && *liveTriage:
			fmt.Fprintln(stderr, "afieval: -judge-quote makes no paid call, and -live-triage calls Afi's model; nothing was run.")
			return 2
		case *quote:
			judge, base = quoteJudge{cfg: cfg}, quoteText{rates: rates}
		case JudgeCompleter == nil:
			fmt.Fprintln(stderr, "afieval: -live needs the judge (JudgeCompleter is nil); nothing was run.")
			return 2
		case BaselineCompleter == nil:
			fmt.Fprintln(stderr, "afieval: -live needs the baseline on Afi's model (BaselineCompleter is nil) for the 80% gate; nothing was run.")
			return 2
		default:
			if judge, err = JudgeCompleter(cfg, JudgeOptions{KeyProfile: *keyProfile, Reasoning: *judgeReasoning}); err != nil {
				fmt.Fprintln(stderr, "afieval: judge:", err)
				return 2
			}
			if base, err = BaselineCompleter(rates, *keyProfile); err != nil {
				fmt.Fprintln(stderr, "afieval: baseline:", err)
				return 2
			}
		}
		spent = &spend{cap: *spendCap}
		judge, base = cappedJudge{inner: judge, cfg: cfg, s: spent}, cappedText{inner: base, rates: rates, s: spent}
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
		ro := RunOptions{Index: i, Path: *path, Rates: rates}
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
		r.Index, r.Scenario, r.ScenarioName, r.Live = i, sc, sc.Name, meter != nil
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
		j.ToneMax = *toneMax
		j.ThinkTokens = *thinkTokens
		j.PairwiseMax = *pairwiseMax
		j.PairwiseOnly = *pairwiseOnly
		if *judgeAt == "extra" {
			j.Only = map[string]bool{}
			for _, cp := range eval.Decisions(r).Checkpoints {
				if len(cp.Extra) > 0 {
					j.Only[cp.Name] = true
				}
			}
		}
		if *quote {
			j.BudgetUSD = 0 // a quote prices every call, so it is never cut short
		}
		jr, err := eval.RunJudge(ctx, j, base, r)
		judged = append(judged, jr)
		if err != nil {
			stop = fmt.Errorf("run %d: %w", i, err)
		}
	}
	bundle := eval.Score(all, judged...)
	report := eval.Report(all, judged...)
	if meter == nil {
		// Recorded triage replays the same: every run must match the first.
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
	if spent != nil {
		q := Quote{JudgeModel: cfg.Model, JudgeCalls: spent.judgeCalls, JudgeUSD: spent.judgeUSD,
			BaselineModel: rates.Model, BaselineCalls: spent.baselineCalls, BaselineUSD: spent.baselineUSD}
		if *quote && stop == nil {
			fmt.Fprintln(stdout, q.line())
			if err := writeQuote(dir, q); err != nil {
				fmt.Fprintln(stderr, "afieval:", err)
				return 1
			}
			return 0
		}
		fmt.Fprintf(stdout, "judge: %d calls US$%.4f, baseline: %d calls US$%.4f\n", q.JudgeCalls, q.JudgeUSD, q.BaselineCalls, q.BaselineUSD)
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
