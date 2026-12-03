package eval

import (
	"fmt"
	"math"
	"strings"

	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// RunScore is one run's scores, violations and gate.
type RunScore struct {
	Run        int         `json:"run"`
	Scores     Scores      `json:"scores"`
	Violations []Violation `json:"violations"`
	Pass       bool        `json:"pass"`
	Reasons    []string    `json:"reasons,omitempty"`
}

// Bundle is everything runs.json holds.
type Bundle struct {
	Scenario string     `json:"scenario"`
	Runs     []Run      `json:"runs"`
	Scored   []RunScore `json:"scores"`
	Judge    []JudgeRun `json:"judge,omitempty"`
	Gate     bool       `json:"gate"` // every run passed
	// Diverged are the cassette runs that differ from the first (Diverged);
	// any fails the gate.
	Diverged []int `json:"diverged,omitempty"`
}

// Score scores runs and applies each run's judge results (matched by run
// index) before gating.
func Score(runs []Run, judge ...JudgeRun) Bundle {
	b := Bundle{Runs: runs, Judge: judge, Gate: len(runs) > 0}
	for _, r := range runs {
		if b.Scenario == "" {
			b.Scenario = r.ScenarioName
			if r.Scenario != nil {
				b.Scenario = r.Scenario.Name
			}
		}
		s := Decisions(r)
		for _, jr := range judge {
			if jr.Run == r.Index {
				ApplyJudge(&s, jr)
			}
		}
		vs := Invariants(r)
		if vs == nil {
			vs = []Violation{}
		}
		pass, why := Gate(s, vs)
		if n := len(r.Unplayed); n > 0 {
			// A scripted act that found nothing to act on means the
			// scenario's moment never happened: the run measured a
			// different week than the oracles describe.
			pass, why = false, append(why, fmt.Sprintf("%d scripted acts found nothing to act on", n))
		}
		b.Scored = append(b.Scored, RunScore{Run: r.Index, Scores: s, Violations: vs, Pass: pass, Reasons: why})
		b.Gate = b.Gate && pass
	}
	return b
}

// Report renders runs (and their judge results) as markdown: the setup, the
// gate per run, the metric table (mean, worst and spread across runs), the
// brain-like traits, every failing moment with its signal ids, the judge's
// lists, and every judge call with its served model.
func Report(runs []Run, judge ...JudgeRun) string {
	b := Score(runs, judge...)
	var w strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&w, f, a...) }
	var sc *Scenario
	if len(runs) > 0 {
		sc = runs[0].Scenario
	}
	if sc == nil {
		sc = &Scenario{Name: b.Scenario}
	}
	p("# Afi eval: %s\n\n", b.Scenario)

	// Setup.
	models := map[string]bool{}
	live := false
	for _, r := range runs {
		if r.Model != "" {
			models[r.Model] = true
		}
		live = live || r.Live
	}
	mode := "cassette (layer A, recorded triage)"
	if live {
		mode = "live (layer B)"
	}
	p("## Setup\n\n")
	p("- Scenario: `%s`, %d signals, %d oracles, %d simulated days\n", b.Scenario, len(sc.Signals), len(sc.Oracles), sc.Days())
	p("- Runs: %d, %s\n", len(runs), mode)
	p("- Afi model (recorded from responses): %s\n", codeList(sortedKeys(models)))
	if models[triage.RecordedModel] {
		p("- Afi spend: unpriced (recorded answers with no rates; afieval's -afi-model and its prices price them), so the spend cap is not tested\n")
	}
	if len(judge) > 0 {
		js := judge[0].Setup
		served := map[string]int{}
		cost := 0.0
		for _, jr := range judge {
			for _, c := range jr.Calls {
				served[c.ServedModel]++
			}
			cost += jr.CostUSD
		}
		var sv []string
		for _, m := range sortedKeys(served) {
			sv = append(sv, fmt.Sprintf("`%s` ×%d", m, served[m]))
		}
		p("- Judge: model `%s`, temperature %g, seed %d, %s and %s A/B order, a separate judge prompt (never Afi's), never shown the oracle\n",
			js.Model, js.Temperature, js.Seed, yes(js.Blinded, "blinded"), yes(js.Shuffled, "shuffled"))
		switch {
		case js.ApprovedModel == "":
			p("- **Warning:** no owner-approved judge was configured; this judge needs the owner's explicit yes\n")
		case js.Model != js.ApprovedModel:
			p("- **Warning:** the judge model is not the owner's `%s`; another judge needs the owner's explicit yes\n", js.ApprovedModel)
		}
		p("- Judge served model per call: %s\n", strings.Join(sv, ", "))
		p("- Judge pricing: $%g/M input, $%g/M output; judge spend US$%.4f (separate from Afi's)\n", js.InputPerMUSD, js.OutputPerMUSD, cost)
		p("- Baseline: plain \"%s\" on `%s`\n", BaselineSystem, js.BaselineModel)
		if js.ThinkTokens > 0 {
			p("- The judge model thinks before it answers: every call's output allowance is widened by %d tokens\n", js.ThinkTokens)
		}
		for _, jr := range judge {
			if jr.Spoken > len(jr.Tone) {
				p("- Run %d: tone judged on an even sample of %d of the %d messages Afi said\n", jr.Run, len(jr.Tone), jr.Spoken)
			}
			for _, s := range jr.Skipped {
				p("- Run %d: judge call %s skipped, its answer was unusable: %s\n", jr.Run, s.Key, s.Why)
			}
		}
	} else {
		p("- Judge: not run (layer C runs only with -live)\n")
	}

	// Gate.
	p("\n## Gate\n\n")
	for _, rs := range b.Scored {
		if rs.Pass {
			p("- run %d: PASS\n", rs.Run)
		} else {
			p("- run %d: FAIL: %s\n", rs.Run, strings.Join(rs.Reasons, "; "))
		}
	}

	// Metric table.
	p("\n## Metrics across %d runs\n\n| metric | mean | worst | spread | gate |\n|---|---|---|---|---|\n", len(runs))
	type metric struct {
		name   string
		get    func(RunScore) (float64, bool)
		higher bool
		gate   string
	}
	ptr := func(get func(Scores) *float64) func(RunScore) (float64, bool) {
		return func(rs RunScore) (float64, bool) {
			if v := get(rs.Scores); v != nil {
				return *v, true
			}
			return 0, false
		}
	}
	val := func(get func(Scores) float64) func(RunScore) (float64, bool) {
		return func(rs RunScore) (float64, bool) { return get(rs.Scores), true }
	}
	tone := map[int]float64{}
	voiceJ, trustJ := map[int]float64{}, map[int]float64{}
	for _, jr := range judge {
		tone[jr.Run] = meanOf(jr.Tone, func(t ToneResult) float64 { return t.Mean })
		voiceJ[jr.Run] = meanOf(jr.Checkpoints, func(c JudgedCheckpoint) float64 { return float64(c.Result.Voice) })
		trustJ[jr.Run] = meanOf(jr.Checkpoints, func(c JudgedCheckpoint) float64 { return float64(c.Result.Trust) })
	}
	fromMap := func(m map[int]float64) func(RunScore) (float64, bool) {
		return func(rs RunScore) (float64, bool) { v, ok := m[rs.Run]; return v, ok }
	}
	metrics := []metric{
		{"needs-you precision", val(func(s Scores) float64 { return s.NeedsYouPrecision }), true, fmt.Sprintf("≥ %.2f", GateNeedsYouPrecision)},
		{"needs-you recall", val(func(s Scores) float64 { return s.NeedsYouRecall }), true, fmt.Sprintf("≥ %.2f", GateNeedsYouRecall)},
		{"still-open recall", val(func(s Scores) float64 { return s.StillOpenRecall }), true, fmt.Sprintf("≥ %.2f", GateNeedsYouRecall)},
		{"ping precision", val(func(s Scores) float64 { return s.PingPrecision }), true, fmt.Sprintf("≥ %.2f", GatePingPrecision)},
		{"clustering F1", val(func(s Scores) float64 { return s.ClusterF1 }), true, fmt.Sprintf("≥ %.2f", GateClusterF1)},
		{"state accuracy", val(func(s Scores) float64 { return s.StateAccuracy }), true, fmt.Sprintf("≥ %.2f", GateState)},
		{"dot accuracy", val(func(s Scores) float64 { return s.DotAccuracy }), true, fmt.Sprintf("≥ %.2f", GateDots)},
		{"channel accuracy", val(func(s Scores) float64 { return s.ChannelAccuracy }), true, "1.00, none invented"},
		{"placement accuracy", val(func(s Scores) float64 { return s.PlacementAccuracy }), true, fmt.Sprintf("≥ %.2f", GatePlacement)},
		{"calm", val(func(s Scores) float64 { return s.Calm }), true, "1.00"},
		{"time-to-surface (steps, max)", val(func(s Scores) float64 { return float64(s.TTSMax) }), false, fmt.Sprintf("≤ %d", GateTimeToSurface)},
		{"must-not-show rows", val(func(s Scores) float64 { return float64(s.MustNotShow) }), false, "0"},
		{"invariant violations", func(rs RunScore) (float64, bool) { return float64(len(rs.Violations)), true }, false, "0"},
		{"pings", val(func(s Scores) float64 { return float64(s.Pings) }), false, ""},
		{"Afi $ per simulated day", val(func(s Scores) float64 { return s.SpendPerDayUSD }), false, ""},
		{"judge: wins vs baseline", ptr(func(s Scores) *float64 { return s.WinBaseline }), true, fmt.Sprintf("≥ %.2f", GateWinBaseline)},
		{"judge: wins vs terse", ptr(func(s Scores) *float64 { return s.WinTerse }), true, fmt.Sprintf("≥ %.2f", GateWinTone)},
		{"judge: wins vs verbose", ptr(func(s Scores) *float64 { return s.WinVerbose }), true, fmt.Sprintf("≥ %.2f", GateWinTone)},
		{"judge: tone (1-5)", fromMap(tone), true, ""},
		{"judge: voice (1-5)", fromMap(voiceJ), true, ""},
		{"judge: trust (1-5)", fromMap(trustJ), true, ""},
	}
	for _, m := range metrics {
		var vs []float64
		for _, rs := range b.Scored {
			if v, ok := m.get(rs); ok {
				vs = append(vs, v)
			}
		}
		if len(vs) == 0 {
			continue
		}
		mean, lo, hi := stats(vs)
		worst := lo
		if !m.higher {
			worst = hi
		}
		prec := "%.2f"
		if strings.HasPrefix(m.name, "Afi $") {
			prec = "%.4f"
		}
		p("| %s | "+prec+" | "+prec+" | "+prec+" | %s |\n", m.name, mean, worst, hi-lo, m.gate)
	}
	mean, _, _ := stats(func() []float64 {
		var out []float64
		for _, rs := range b.Scored {
			out = append(out, rs.Scores.SpendPerDayUSD)
		}
		return out
	}())
	p("\n$ per simulated day (Afi, mean): US$%.4f\n", mean)

	// Traits.
	traits := map[string][2]int{}
	for _, rs := range b.Scored {
		for k, ok := range rs.Scores.Traits {
			t := traits[k]
			t[1]++
			if ok {
				t[0]++
			}
			traits[k] = t
		}
	}
	if len(traits) > 0 {
		p("\n## Brain-like traits\n\n| trait | passed |\n|---|---|\n")
		for _, k := range sortedKeys(traits) {
			p("| %s | %d/%d |\n", k, traits[k][0], traits[k][1])
		}
	}

	// Failing moments.
	var ix *index
	sigs := func(key string) string {
		if id, ok := strings.CutPrefix(key, "id:"); ok && ix != nil {
			if ids := ix.signals(id); len(ids) > 0 {
				return " [" + strings.Join(ids, ", ") + "]"
			}
			return ""
		}
		var ids []string
		seen := map[string]bool{}
		for _, s := range sc.Signals {
			if s.Label.ThreadTruth != nil && *s.Label.ThreadTruth == key && !seen[s.ID()] {
				seen[s.ID()] = true
				ids = append(ids, s.ID())
			}
		}
		if len(ids) == 0 {
			return ""
		}
		return " [" + strings.Join(ids, ", ") + "]"
	}
	p("\n## Failing moments\n")
	failed := false
	for i, rs := range b.Scored {
		ix = newIndex(&runs[i])
		var lines []string
		for _, v := range rs.Violations {
			lines = append(lines, fmt.Sprintf("%s %s: %s", v.At.In(sc.Loc()).Format("Mon 2 Jan 15:04"), v.Rule, v.String()[len(v.Rule)+2:]))
		}
		for _, u := range runs[i].Unplayed {
			lines = append(lines, "unplayed act: "+u)
		}
		for _, cs := range rs.Scores.Checkpoints {
			for _, k := range cs.Missed {
				lines = append(lines, fmt.Sprintf("%s: missed %s%s", cs.Name, k, sigs(k)))
			}
			for _, k := range cs.Extra {
				lines = append(lines, fmt.Sprintf("%s: needs-you row not wanted: %s%s", cs.Name, k, sigs(k)))
			}
			for _, k := range cs.StillOpenMissed {
				lines = append(lines, fmt.Sprintf("%s: not in Still open: %s%s", cs.Name, k, sigs(k)))
			}
			for _, k := range cs.Shown {
				lines = append(lines, fmt.Sprintf("%s: shown but must not be: %s%s", cs.Name, k, sigs(k)))
			}
			for _, m := range append(append(append([]string{}, cs.StateMiss...), cs.DotMiss...), cs.PlaceMiss...) {
				k, _, _ := strings.Cut(m, " ")
				lines = append(lines, fmt.Sprintf("%s: %s%s", cs.Name, m, sigs(k)))
			}
			if cs.ChannelOK != nil && !*cs.ChannelOK {
				lines = append(lines, fmt.Sprintf("%s: channels %v", cs.Name, cs.Channels))
			}
			if cs.Calm != nil && !*cs.Calm {
				lines = append(lines, fmt.Sprintf("%s: not calm, %d rows", cs.Name, cs.Rows))
			}
		}
		for _, sid := range sortedKeys(rs.Scores.TimeToSurface) {
			if n := rs.Scores.TimeToSurface[sid]; n < 0 || n > GateTimeToSurface {
				lines = append(lines, fmt.Sprintf("time-to-surface %d steps [%s]", n, sid))
			}
		}
		for _, k := range sortedKeys(rs.Scores.Traits) {
			if !rs.Scores.Traits[k] {
				lines = append(lines, fmt.Sprintf("trait %s failed", k))
			}
		}
		for _, o := range rs.Scores.Unscored {
			lines = append(lines, fmt.Sprintf("no checkpoint for oracle %q", o))
		}
		if len(lines) == 0 {
			continue
		}
		failed = true
		p("\n### run %d\n\n", rs.Run)
		for _, l := range lines {
			p("- %s\n", l)
		}
	}
	if !failed {
		p("\nNone.\n")
	}

	// Judge lists and calls.
	for _, jr := range judge {
		p("\n## Judge, run %d\n\n", jr.Run)
		for _, c := range jr.Checkpoints {
			m := c.Match
			p("- **%s**: voice %d, trust %d; missed %s; noise %s; wrong %s; counted %d misses, %d noise, %d wrong, %d disagreements\n",
				c.Name, c.Result.Voice, c.Result.Trust, quoteList(c.Result.Missed), quoteList(c.Result.Noise), quoteList(c.Result.Wrong),
				len(m.Misses), len(m.Noise), len(m.Wrong), len(m.Disagree))
		}
		for _, k := range []string{PairBaseline, PairTerse, PairVerbose} {
			if rate, n := WinRate(jr.Pairwise, k); n > 0 {
				p("- Afi vs %s: won %.0f%% of %d\n", k, rate*100, n)
			}
		}
		if len(jr.Tone) > 0 {
			p("\n| tone | register | mean | message |\n|---|---|---|---|\n")
			for i, t := range jr.Tone {
				p("| %d | %s | %.1f | %s |\n", i+1, t.Register, t.Mean, cell(t.Text))
			}
		}
		p("\n<details><summary>Judge calls (%d), served model each</summary>\n\n| call | served | US$ |\n|---|---|---|\n", len(jr.Calls))
		for _, c := range jr.Calls {
			p("| %s | served `%s` | %.5f |\n", cell(c.Key), c.ServedModel, c.CostUSD)
		}
		p("\n</details>\n")
	}
	return w.String()
}

func stats(vs []float64) (mean, lo, hi float64) {
	if len(vs) == 0 {
		return 0, 0, 0
	}
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, v := range vs {
		mean += v
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	return mean / float64(len(vs)), lo, hi
}

func meanOf[T any](xs []T, f func(T) float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += f(x)
	}
	return s / float64(len(xs))
}

func codeList(ss []string) string {
	if len(ss) == 0 {
		return "(none recorded)"
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = "`" + s + "`"
	}
	return strings.Join(out, ", ")
}

func quoteList(ss []string) string {
	if len(ss) == 0 {
		return "none"
	}
	return "\"" + strings.Join(ss, "\", \"") + "\""
}

func cell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, "|", "\\|")
}

func yes(b bool, word string) string {
	if b {
		return word
	}
	return "not " + word
}
