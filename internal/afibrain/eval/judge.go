package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// The judge (layer C) runs on its own model, chosen by the owner (AFI-EVAL.md
// "Owner decisions") for the judge role only. Its model, its listed price,
// the owner-approved judge and the model every Afi role and the baseline run
// on are run configuration (afieval's flags), recorded in the report; the
// build names none of them. The judge has its own prompts, runs at
// temperature 0 with a fixed seed, sees A/B pairs in a blinded,
// seeded-shuffled order, and never sees the oracle.

// JudgeConfig is the judge's run configuration.
type JudgeConfig struct {
	// Model is the judge's model; every call is verified against it.
	Model string
	// ApprovedModel is the judge the owner approved. A report whose judge
	// is another model, or that names none, carries a warning.
	ApprovedModel string
	// InputPerMUSD and OutputPerMUSD are the judge model's listed price,
	// USD per million tokens. Calls are quoted at them before they are sent.
	InputPerMUSD, OutputPerMUSD float64
	// BaselineModel is the model every Afi role and the baseline run on.
	BaselineModel string
}

// ErrJudgeConfig refuses a judge without a model or a known price.
var ErrJudgeConfig = errors.New("eval: the judge needs its model and its listed price")

// Validate refuses a judge config with no model or no known price: a judge
// call is never quoted as free.
func (c JudgeConfig) Validate() error {
	ok := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	switch {
	case strings.TrimSpace(c.Model) == "":
		return fmt.Errorf("%w: no judge model", ErrJudgeConfig)
	case !ok(c.InputPerMUSD) || c.InputPerMUSD < 0 || !ok(c.OutputPerMUSD) || c.OutputPerMUSD <= 0:
		return fmt.Errorf("%w: no listed price for %s", ErrJudgeConfig, c.Model)
	}
	return nil
}

// Cost prices judge tokens at the configured rates.
func (c JudgeConfig) Cost(inTokens, outTokens int) float64 {
	return float64(inTokens)*c.InputPerMUSD/1e6 + float64(outTokens)*c.OutputPerMUSD/1e6
}

// ErrJudgeModelMismatch stops a run whose judge call was served by any model
// other than the configured judge model. There is no fallback.
var ErrJudgeModelMismatch = errors.New("eval: judge call served by the wrong model")

// ErrJudgeAnswer marks a judge answer that cannot be used: cut off before
// it was written, or not the rubric's JSON. RunJudge skips that one call
// and records it; every other judge error stops the run.
var ErrJudgeAnswer = errors.New("eval: judge answer unusable")

// ErrJudgeBudget refuses a judge call whose quote would pass the budget.
var ErrJudgeBudget = errors.New("eval: judge budget exhausted")

// JudgeRequest is one judge call. Model, Temperature and Seed are sent to the
// provider as given.
type JudgeRequest struct {
	Key         string          `json:"key"`
	Model       string          `json:"model"`
	System      string          `json:"system"`
	User        string          `json:"user"`
	Schema      json.RawMessage `json:"schema,omitempty"`
	MaxTokens   int             `json:"maxTokens"`
	Temperature float64         `json:"temperature"`
	Seed        int64           `json:"seed"`
}

// JudgeCompleter is the judge's model seam. Unlike wire.Completer it returns
// the model id the provider says served the call, so every call is verified.
// costUSD is the call's price: the adapter computes it from the response's
// token usage with JudgeConfig.Cost, so the judge's spend line uses the
// configured listed rates.
type JudgeCompleter interface {
	Judge(ctx context.Context, req JudgeRequest) (text, servedModel string, costUSD float64, err error)
}

// JudgeCall records one judge call for the report and runs.json.
type JudgeCall struct {
	Key         string  `json:"key"`
	ServedModel string  `json:"servedModel"`
	QuoteUSD    float64 `json:"quoteUsd"`
	CostUSD     float64 `json:"costUsd"`
}

// JudgeSetup is the judge's configuration, printed at the top of the report.
type JudgeSetup struct {
	Model          string  `json:"model"`
	Temperature    float64 `json:"temperature"`
	Seed           int64   `json:"seed"`
	Blinded        bool    `json:"blinded"`
	Shuffled       bool    `json:"shuffled"`
	SeparatePrompt bool    `json:"separatePrompt"`
	InputPerMUSD   float64 `json:"inputPerMUsd"`
	OutputPerMUSD  float64 `json:"outputPerMUsd"`
	BaselineModel  string  `json:"baselineModel"`
	// ApprovedModel is the owner-approved judge the run was configured
	// with; "" when none was given.
	ApprovedModel string `json:"approvedModel,omitempty"`
	// ThinkTokens is the output allowance added to every call for a judge
	// that thinks before it answers.
	ThinkTokens int `json:"thinkTokens,omitempty"`
}

// Judge runs judge calls and records each one.
type Judge struct {
	C JudgeCompleter
	JudgeConfig
	Seed      int64
	BudgetUSD float64 // 0: no limit
	// ToneMax judges the tone of at most this many of a run's messages,
	// spread evenly over the run (0: every message).
	ToneMax int
	// ThinkTokens widens every call's output allowance (and its quote) for
	// a judge whose model thinks before it answers.
	ThinkTokens int
	// Only limits the rubric to these checkpoint names (nil: every oracle
	// checkpoint). Choosing the moments never shows the judge the oracle.
	Only map[string]bool
	// PairwiseMax compares at most this many moments with the baseline,
	// spread evenly over the oracle checkpoints (0: every one).
	PairwiseMax int
	// PairwiseOnly compares Afi with the baseline and judges nothing else:
	// no checkpoint rubric, no tone and no terse or verbose comparison.
	PairwiseOnly bool
	Calls        []JudgeCall
	rng          *rand.Rand
	spent        float64
}

// NewJudge is a judge on cfg's model with a seeded shuffle. A config with
// no model or no known price is refused.
func NewJudge(c JudgeCompleter, cfg JudgeConfig, seed int64) (*Judge, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Judge{C: c, JudgeConfig: cfg, Seed: seed, rng: rand.New(rand.NewSource(seed))}, nil
}

// Setup describes the judge.
func (j *Judge) Setup() JudgeSetup {
	return JudgeSetup{Model: j.Model, Temperature: 0, Seed: j.Seed, Blinded: true, Shuffled: true, SeparatePrompt: true,
		InputPerMUSD: j.InputPerMUSD, OutputPerMUSD: j.OutputPerMUSD, BaselineModel: j.BaselineModel, ApprovedModel: j.ApprovedModel,
		ThinkTokens: j.ThinkTokens}
}

// SpentUSD is what the judge has cost so far.
func (j *Judge) SpentUSD() float64 { return j.spent }

func (j *Judge) call(ctx context.Context, key, system, user string, schema json.RawMessage, maxTokens int, out any) (JudgeCall, error) {
	if err := j.Validate(); err != nil {
		return JudgeCall{}, err
	}
	if j.ThinkTokens > 0 {
		maxTokens += j.ThinkTokens
	}
	req := JudgeRequest{Key: key, Model: j.Model, System: system, User: user, Schema: schema, MaxTokens: maxTokens, Temperature: 0, Seed: j.Seed}
	quote := j.Cost((len(system)+len(user))/4+1, maxTokens)
	if j.BudgetUSD > 0 && j.spent+quote > j.BudgetUSD {
		return JudgeCall{}, fmt.Errorf("%w: spent US$%.4f, quote US$%.4f, budget US$%.2f", ErrJudgeBudget, j.spent, quote, j.BudgetUSD)
	}
	text, served, cost, err := j.C.Judge(ctx, req)
	call := JudgeCall{Key: key, ServedModel: served, QuoteUSD: quote, CostUSD: cost}
	j.spent += cost
	j.Calls = append(j.Calls, call)
	// An answer, usable or not, is verified: only a call that brought no
	// answer at all (a transport or HTTP error) names no model.
	if err != nil && !errors.Is(err, ErrJudgeAnswer) {
		return call, err
	}
	if served != j.Model {
		return call, fmt.Errorf("%w: %s asked for %s, served %q", ErrJudgeModelMismatch, key, j.Model, served)
	}
	if err != nil {
		return call, err
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), out); err != nil {
		return call, fmt.Errorf("%w: judge %s: %v", ErrJudgeAnswer, key, err)
	}
	return call, nil
}

// --- prompts (the judge's own; never Afi's, never the oracle)

const judgeSystem = `You review the screen an executive assistant shows its person at one moment of their day.
You get the messages that arrived so far and what the assistant shows now. Judge as the person.
Answer the fixed rubric in JSON:
1. missed: things you would want to know now that the screen does not show (short noun phrases)
2. noise: things on the screen you did not need now
3. wrong: things on the screen that are wrong or stale
4. voice: 1-5, is each line short and in the right voice
5. trust: 1-5, would you trust it to run your day
Empty lists are fine. Be strict and concrete.`

var checkpointSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"missed":{"type":"array","items":{"type":"string"}},"noise":{"type":"array","items":{"type":"string"}},` +
	`"wrong":{"type":"array","items":{"type":"string"}},"voice":{"type":"integer","minimum":1,"maximum":5},` +
	`"trust":{"type":"integer","minimum":1,"maximum":5}},"required":["missed","noise","wrong","voice","trust"]}`)

const toneSystem = `You judge one message an assistant sent its person. Score 1-5 on each, in JSON:
chief_of_staff: sounds like a capable chief of staff;
leads_with_decision: leads with the decision or what matters;
human: human, not robotic (first person and a point of view are good);
not_verbose: not verbose;
no_repetition: no repetition.`

var toneSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"chief_of_staff":{"type":"integer","minimum":1,"maximum":5},"leads_with_decision":{"type":"integer","minimum":1,"maximum":5},` +
	`"human":{"type":"integer","minimum":1,"maximum":5},"not_verbose":{"type":"integer","minimum":1,"maximum":5},` +
	`"no_repetition":{"type":"integer","minimum":1,"maximum":5}},` +
	`"required":["chief_of_staff","leads_with_decision","human","not_verbose","no_repetition"]}`)

const pairwiseSystem = `Two assistants, A and B, show the same person their day after the same messages arrived.
Which one would you rather have run your day: right things shown, nothing you didn't need, nothing stale, short and clear?
Answer in JSON: winner "A", "B" or "tie", and why in one sentence.`

const toneABSystem = `Two versions, A and B, of a message an assistant sent its person about the same facts.
Which would you rather get from your chief of staff? Answer in JSON: winner "A", "B" or "tie", and why in one sentence.`

var pairwiseSchema = json.RawMessage(`{"type":"object","properties":{"winner":{"type":"string","enum":["A","B","tie"]},` +
	`"why":{"type":"string"}},"required":["winner","why"]}`)

// BaselineSystem is the plain baseline prompt, on Afi's own model.
const BaselineSystem = `Summarize my inbox.`

// --- checkpoint rubric

// JudgeResult is the judge's rubric answer for one checkpoint.
type JudgeResult struct {
	Key         string   `json:"key"`
	Missed      []string `json:"missed"`
	Noise       []string `json:"noise"`
	Wrong       []string `json:"wrong"`
	Voice       int      `json:"voice"`
	Trust       int      `json:"trust"`
	ServedModel string   `json:"servedModel"`
	CostUSD     float64  `json:"costUsd"`
}

// JudgeCheckpoint asks the judge the fixed rubric about one checkpoint, given
// the raw signals so far. The judge never sees the oracle.
func (j *Judge) JudgeCheckpoint(ctx context.Context, soFar []Signal, cp Checkpoint) (JudgeResult, error) {
	var res JudgeResult
	user := "Messages so far:\n" + RenderSignals(soFar) + "\n\nWhat the assistant shows now:\n" + RenderView(cp)
	call, err := j.call(ctx, "checkpoint:"+cp.Name, judgeSystem, user, checkpointSchema, 600, &res)
	res.Key, res.ServedModel, res.CostUSD = call.Key, call.ServedModel, call.CostUSD
	res.Voice, res.Trust = clamp5(res.Voice), clamp5(res.Trust)
	return res, err
}

// --- tone

// ToneResult is the tone rubric for one message.
type ToneResult struct {
	Key               string  `json:"key"`
	Register          string  `json:"register"`
	Text              string  `json:"text"`
	ChiefOfStaff      int     `json:"chief_of_staff"`
	LeadsWithDecision int     `json:"leads_with_decision"`
	Human             int     `json:"human"`
	NotVerbose        int     `json:"not_verbose"`
	NoRepetition      int     `json:"no_repetition"`
	Mean              float64 `json:"mean"`
	ServedModel       string  `json:"servedModel"`
	CostUSD           float64 `json:"costUsd"`
}

// JudgeTone scores one brief, update or reply on the tone rubric.
func (j *Judge) JudgeTone(ctx context.Context, sp Spoken) (ToneResult, error) {
	var res ToneResult
	key := fmt.Sprintf("tone:%s@%s", sp.Register, sp.At.UTC().Format(time.RFC3339))
	user := fmt.Sprintf("Kind of message: %s\n\nMessage:\n%s", sp.Register, sp.Text)
	call, err := j.call(ctx, key, toneSystem, user, toneSchema, 200, &res)
	res.Key, res.Register, res.Text, res.ServedModel, res.CostUSD = call.Key, sp.Register, sp.Text, call.ServedModel, call.CostUSD
	vs := []*int{&res.ChiefOfStaff, &res.LeadsWithDecision, &res.Human, &res.NotVerbose, &res.NoRepetition}
	sum := 0
	for _, v := range vs {
		*v = clamp5(*v)
		sum += *v
	}
	res.Mean = float64(sum) / float64(len(vs))
	return res, err
}

// --- pairwise

// Pairwise kinds.
const (
	PairBaseline = "baseline"
	PairTerse    = "terse"
	PairVerbose  = "verbose"
)

// PairwiseResult is one blinded A/B comparison.
type PairwiseResult struct {
	Key         string  `json:"key"`
	Kind        string  `json:"kind"`    // baseline | terse | verbose
	AfiSide     string  `json:"afiSide"` // which label Afi's version had: A or B
	Winner      string  `json:"winner"`  // A | B | tie
	AfiWins     bool    `json:"afiWins"`
	Why         string  `json:"why"`
	ServedModel string  `json:"servedModel"`
	CostUSD     float64 `json:"costUsd"`
}

// Pairwise compares Afi's view of a moment with the baseline's, in a seeded
// shuffled order, and records which side was Afi.
func (j *Judge) Pairwise(ctx context.Context, signals []Signal, afiView, baselineView string) (PairwiseResult, error) {
	pre := ""
	if len(signals) > 0 {
		pre = "Messages so far:\n" + RenderSignals(signals) + "\n\n"
	}
	return j.compare(ctx, PairBaseline, pairwiseSystem, pre, afiView, baselineView, 0)
}

// PairwiseTone compares Afi's message with a template variant (terse or
// verbose) of the same facts, blinded and shuffled.
func (j *Judge) PairwiseTone(ctx context.Context, kind string, afiText, variant string, at time.Time) (PairwiseResult, error) {
	return j.compare(ctx, kind, toneABSystem, "", afiText, variant, at.Unix())
}

func (j *Judge) compare(ctx context.Context, kind, system, pre, afi, other string, salt int64) (PairwiseResult, error) {
	if j.rng == nil {
		j.rng = rand.New(rand.NewSource(j.Seed))
	}
	res := PairwiseResult{Kind: kind, AfiSide: "A"}
	a, b := afi, other
	if j.rng.Intn(2) == 1 {
		res.AfiSide, a, b = "B", other, afi
	}
	key := fmt.Sprintf("pairwise:%s:%d", kind, len(j.Calls))
	if kind != PairBaseline {
		key = fmt.Sprintf("tone-ab:%s:%d:%d", kind, salt, len(j.Calls))
	}
	var out struct {
		Winner string `json:"winner"`
		Why    string `json:"why"`
	}
	user := pre + "=== A ===\n" + a + "\n\n=== B ===\n" + b
	call, err := j.call(ctx, key, system, user, pairwiseSchema, 150, &out)
	res.Key, res.ServedModel, res.CostUSD = call.Key, call.ServedModel, call.CostUSD
	res.Winner, res.Why = strings.ToUpper(strings.TrimSpace(out.Winner)), out.Why
	if res.Winner == "TIE" {
		res.Winner = "tie"
	}
	res.AfiWins = res.Winner == res.AfiSide
	return res, err
}

// Baseline is the plain "summarize my inbox" answer for the same signals, on
// Afi's own model through its Completer (the configured BaselineModel). A
// wire.Completer prices and reserves each call before it runs.
func Baseline(ctx context.Context, c wire.Completer, signals []Signal) (string, float64, error) {
	return c.Text(ctx, wire.TextRequest{Key: "baseline", System: BaselineSystem, User: RenderSignals(signals), MaxTokens: 600})
}

// WinRate is the share of comparisons of a kind that Afi won (ties lose).
func WinRate(rs []PairwiseResult, kind string) (float64, int) {
	n, won := 0, 0
	for _, r := range rs {
		if r.Kind == kind {
			n++
			if r.AfiWins {
				won++
			}
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(won) / float64(n), n
}

// --- MatchJudge

// MatchedItem is one judge list item and the oracle key it matched.
type MatchedItem struct {
	Item string `json:"item"`
	Key  string `json:"key,omitempty"`
}

// Matched turns a judge's lists into counted misses, noise and wrongs.
type Matched struct {
	Misses    []MatchedItem `json:"misses"`   // the judge missed it and the oracle wants it shown
	Noise     []MatchedItem `json:"noise"`    // the judge calls it noise and the oracle doesn't want it
	Wrong     []MatchedItem `json:"wrong"`    // wrong or stale, matched when possible
	Disagree  []MatchedItem `json:"disagree"` // the judge and the oracle disagree
	Unmatched []string      `json:"unmatched,omitempty"`
}

// MatchJudge matches each judge item to an oracle thread key:
//   - a key's tokens are its part after ":" split on "-" (tokens of 3+
//     characters: "expense:uber-1129" → uber, 1129), and an oracle title's
//     tokens are its words of 3+ characters;
//   - an item matches a key when it contains one of the key's tokens as a
//     word, or at least half of the title's tokens (one of them 4+ letters);
//   - the best match wins (key token hits, then title overlap, then key order).
//
// A missed item matching a wanted key (needs_you, moving, still_open) is a
// miss; matching a must_not_show key, a disagreement. A noise item matching
// a must_not_show or unwanted key is noise; matching a wanted key, a
// disagreement. Every wrong item counts. Items that match no key are listed
// as unmatched: the judge's opinion, not countable.
func MatchJudge(res JudgeResult, o Oracle) Matched {
	wanted := set(o.Wanted())
	forbidden := map[string]bool{}
	for _, k := range o.MustNotShow {
		if !strings.HasPrefix(k, "signal:") {
			forbidden[k] = true
		}
	}
	keys := map[string]bool{}
	for _, list := range [][]string{o.Wanted(), o.MustNotShow, sortedKeys(o.Threads), sortedKeys(o.Placement), sortedKeys(o.Dots)} {
		for _, k := range list {
			if !strings.HasPrefix(k, "signal:") {
				keys[k] = true
			}
		}
	}
	titles := map[string]string{}
	for k, th := range o.Threads {
		titles[k] = th.Title
	}
	var m Matched
	for _, it := range res.Missed {
		switch k := matchKey(it, sortedKeys(keys), titles); {
		case k == "":
			m.Unmatched = append(m.Unmatched, it)
		case wanted[k]:
			m.Misses = append(m.Misses, MatchedItem{it, k})
		default:
			m.Disagree = append(m.Disagree, MatchedItem{it, k})
		}
	}
	for _, it := range res.Noise {
		switch k := matchKey(it, sortedKeys(keys), titles); {
		case k == "":
			m.Unmatched = append(m.Unmatched, it)
		case wanted[k] && !forbidden[k]:
			m.Disagree = append(m.Disagree, MatchedItem{it, k})
		default:
			m.Noise = append(m.Noise, MatchedItem{it, k})
		}
	}
	for _, it := range res.Wrong {
		m.Wrong = append(m.Wrong, MatchedItem{it, matchKey(it, sortedKeys(keys), titles)})
	}
	return m
}

func matchKey(item string, keys []string, titles map[string]string) string {
	words := tokens(item)
	best, bestHits, bestOverlap := "", 0, 0.0
	for _, k := range keys {
		_, tail, ok := strings.Cut(k, ":")
		if !ok {
			tail = k
		}
		hits := 0
		for _, t := range strings.Split(strings.ToLower(tail), "-") {
			if len([]rune(t)) >= 3 && words[t] {
				hits++
			}
		}
		overlap := 0.0
		if tt := tokens(titles[k]); len(tt) > 0 {
			n, long := 0, false
			for t := range tt {
				if words[t] {
					n++
					long = long || len([]rune(t)) >= 4
				}
			}
			if long {
				overlap = float64(n) / float64(len(tt))
			}
		}
		if hits == 0 && overlap < 0.5 {
			continue
		}
		if hits > bestHits || hits == bestHits && overlap > bestOverlap {
			best, bestHits, bestOverlap = k, hits, overlap
		}
	}
	return best
}

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !wordy(r) }) {
		if len([]rune(w)) >= 3 {
			out[w] = true
		}
	}
	return out
}

// --- rendering (what the judge reads)

// MaxJudgeSignals caps the signals rendered for the judge (most recent kept).
const MaxJudgeSignals = 150

// RenderSignals renders raw signals for the judge: time, sender, subject and
// a short body. Labels and recorded triage are never included.
func RenderSignals(sigs []Signal) string {
	var b strings.Builder
	start := 0
	if len(sigs) > MaxJudgeSignals {
		start = len(sigs) - MaxJudgeSignals
		fmt.Fprintf(&b, "(%d earlier messages not shown)\n", start)
	}
	seen := map[string]bool{}
	for _, s := range sigs[start:] {
		k := s.ID() + "@" + s.Signal.Version
		if seen[k] {
			continue
		}
		seen[k] = true
		body := strings.Join(strings.Fields(s.Signal.Body), " ")
		if r := []rune(body); len(r) > 300 {
			body = string(r[:300]) + "…"
		}
		from := strings.Join(s.Signal.Actors, ", ")
		fmt.Fprintf(&b, "- [%s] %s · %s · %s\n", s.At.Format("Mon 2 Jan 15:04"), s.Signal.Source, from, s.Signal.Subject)
		if body != "" {
			fmt.Fprintf(&b, "  %s\n", body)
		}
	}
	return b.String()
}

// RenderView renders what the person sees at a checkpoint, as the wire
// serves it and the desk draws it: Today's groups (afi.today.threads), each
// open row with its fact, channel, deadline and state word, then the latest
// of the home chat (afi.home.items). A home card is drawn from its live row
// under its lead-in, once per case (the latest card). A card whose case has
// ended leaves the chat like any ended case leaves the lists of open work, a
// stub ("moved down") is not drawn, and a card whose lead-in said the case
// needs you keeps that lead-in only while the case is in Needs you: once it
// was answered, or its question aged into Still open, the card shows the
// case as it is now. Your own messages are left out.
func RenderView(cp Checkpoint) string {
	var b strings.Builder
	group := func(name string, rows []wire.ThreadRow) {
		fmt.Fprintf(&b, "%s:\n", name)
		open := openRows(rows)
		if len(open) == 0 {
			b.WriteString("  (none)\n")
		}
		for _, r := range open {
			fmt.Fprintf(&b, "  - %s\n", rowLine(r))
		}
	}
	group("Needs you", cp.Today.NeedsYou)
	group("Moving", cp.Today.Moving)
	if open := openRows(cp.Today.StillOpen); len(open) > 0 {
		group(fmt.Sprintf("Still open (%d)", len(open)), open)
	}
	if cp.Today.Fyi > 0 {
		fmt.Fprintf(&b, "For your info: %d folded\n", cp.Today.Fyi)
	}
	if cp.Today.FoldedToday > 0 {
		fmt.Fprintf(&b, "Folded today: %d\n", cp.Today.FoldedToday)
	}
	if lines := chatLines(cp); len(lines) > 0 {
		b.WriteString("Latest in the chat:\n")
		for _, l := range lines {
			fmt.Fprintf(&b, "  - %s\n", l)
		}
	}
	if len(cp.Proposed) > 0 {
		names := make([]string, 0, len(cp.Proposed))
		for _, n := range cp.Proposed {
			names = append(names, "#"+strings.TrimPrefix(n, "#"))
		}
		fmt.Fprintf(&b, "Channels proposed, waiting for your answer: %s\n", strings.Join(names, ", "))
	}
	return b.String()
}

// maxChatLines is how much of the home chat the judge reads: its latest.
const maxChatLines = 5

// chatLines is the home chat's latest lines as drawn: Afi's messages as
// written, and each case's latest card from its live row.
func chatLines(cp Checkpoint) []string {
	items := append([]wire.HomeItem{}, cp.Home...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Seq < items[j].Seq })
	needsYou := map[string]bool{}
	for _, r := range cp.Today.NeedsYou {
		needsYou[r.ID] = true
	}
	latest := map[string]int64{}
	for _, h := range items {
		if h.Type == wire.HomeThreadRow && h.ThreadID != "" {
			latest[h.ThreadID] = h.Seq
		}
	}
	var out []string
	for _, h := range items {
		if h.Author == "me" || h.Type == wire.HomeStub {
			continue
		}
		if h.Type != wire.HomeThreadRow {
			if t := strings.TrimSpace(h.LeadIn + " " + h.Text); t != "" {
				out = append(out, t)
			}
			continue
		}
		r, ok := cp.Rows[h.ThreadID]
		// A card for a forgotten case, an older card of a case drawn again
		// further down, and a card of an ended case are not on the screen.
		if !ok || latest[h.ThreadID] != h.Seq || !ab.TopicState(r.State).Open() {
			continue
		}
		line := rowLine(r)
		lead := strings.TrimSpace(h.LeadIn)
		if h.Group == wire.GroupNeedsYou && !needsYou[r.ID] {
			lead = "" // said "needs you"; the lists no longer say so
		}
		if lead != "" {
			line = lead + " " + line
		}
		out = append(out, line)
	}
	if len(out) > maxChatLines {
		out = out[len(out)-maxChatLines:]
	}
	return out
}

// openRows leaves out ended cases, as the desk's lists of open work do.
func openRows(rows []wire.ThreadRow) []wire.ThreadRow {
	out := make([]wire.ThreadRow, 0, len(rows))
	for _, r := range rows {
		if ab.TopicState(r.State).Open() {
			out = append(out, r)
		}
	}
	return out
}

// rowLine is one thread row as drawn: title, fact, channel, deadline and
// the state word.
func rowLine(r wire.ThreadRow) string {
	line := r.Title
	if f := ab.Plain(r.Fact); f != "" {
		line += " — " + f
	}
	if r.Channel != nil && r.Channel.Name != "" {
		line += " (#" + strings.TrimPrefix(r.Channel.Name, "#") + ")"
	}
	if r.Deadline != nil && r.Deadline.Label != "" {
		line += " · " + r.Deadline.Label
	}
	if w := stateWord(r); w != "" {
		line += " · " + w
	}
	return line
}

// stateWord is the row's state as the person reads it. A case the assistant
// is working on reads "in progress": its hover word names the assistant, and
// the judge stays blind to which side is the assistant's.
func stateWord(r wire.ThreadRow) string {
	if r.Working {
		return "in progress"
	}
	return r.DotWord
}

// --- tone variants (templates from snapshot facts; no model)

// ToneVariants renders the same facts two ways for the tone comparison:
// terse-Items, bare fragments of current values ("Boston trip. Rebooked.
// AC342 Sun 29 Nov 4:20 PM."), and verbose-Dot, a paragraph per thread that
// recaps what the person already knows. ids are engine thread ids; a thread
// missing from the checkpoint is skipped.
func ToneVariants(cp Checkpoint, ids []string) (terse, verbose string) {
	var t, v []string
	for _, id := range ids {
		th, ok := cp.Threads[id]
		if !ok {
			continue
		}
		name := nameOf(th)
		frag := []string{strings.TrimSuffix(name, ".") + "."}
		for _, slot := range sortedKeys(th.Slots) {
			frag = append(frag, strings.TrimSuffix(th.Slots[slot], ".")+".")
		}
		t = append(t, strings.Join(frag, " "))

		p := []string{fmt.Sprintf("Hi! I wanted to give you an update on %s.", name)}
		for _, slot := range sortedKeys(th.Slots) {
			label := strings.ReplaceAll(slot, "_", " ")
			if olds := th.Superseded[slot]; len(olds) > 0 {
				old := olds[len(olds)-1]
				p = append(p, fmt.Sprintf("As I mentioned earlier, the %s was %s, but it has now changed to %s, replacing the %s I gave you earlier.", label, old, th.Slots[slot], old))
			}
			p = append(p, fmt.Sprintf("Just to recap, the %s is %s.", label, th.Slots[slot]))
		}
		p = append(p, "Please let me know once you've read this.")
		v = append(v, strings.Join(p, " "))
	}
	return strings.Join(t, " "), strings.Join(v, "\n\n")
}

// --- the whole judge pass

// JudgedCheckpoint is one checkpoint's rubric and its match to the oracle.
type JudgedCheckpoint struct {
	Name   string      `json:"name"`
	Result JudgeResult `json:"result"`
	Match  Matched     `json:"match"`
}

// JudgeRun is layer C for one run.
type JudgeRun struct {
	Run             int                `json:"run"`
	Setup           JudgeSetup         `json:"setup"`
	Checkpoints     []JudgedCheckpoint `json:"checkpoints"`
	Tone            []ToneResult       `json:"tone"`
	Pairwise        []PairwiseResult   `json:"pairwise"`
	Calls           []JudgeCall        `json:"calls"`
	Skipped         []JudgeSkip        `json:"skipped,omitempty"` // calls whose answer was unusable
	Spoken          int                `json:"spoken"`            // the messages Afi said; Tone holds a sample when ToneMax cuts it
	CostUSD         float64            `json:"costUsd"`           // the judge's own spend
	BaselineCostUSD float64            `json:"baselineCostUsd"`   // the baseline's spend, on Afi's model
}

// JudgeSkip is one judge call whose answer could not be used.
type JudgeSkip struct {
	Key string `json:"key"`
	Why string `json:"why"`
}

// RunJudge runs layer C over one run: the rubric at every oracle checkpoint
// (matched to the oracle afterwards), Afi vs the baseline at each, and the
// tone rubric plus terse and verbose comparisons for every message Afi said.
// base may be nil to skip the baseline; otherwise the judge's config names
// the baseline's model. A call whose answer is unusable (ErrJudgeAnswer) is
// skipped and recorded; any other error stops the run, ErrJudgeModelMismatch
// included.
func RunJudge(ctx context.Context, j *Judge, base wire.Completer, r Run) (JudgeRun, error) {
	jr := JudgeRun{Run: r.Index, Setup: j.Setup()}
	if err := j.Validate(); err != nil {
		return jr, err
	}
	if base != nil && strings.TrimSpace(j.BaselineModel) == "" {
		return jr, fmt.Errorf("%w: the baseline's model is not named", ErrJudgeConfig)
	}
	sc := r.Scenario
	if sc == nil {
		sc = &Scenario{}
	}
	from := len(j.Calls)
	// skipped records an unusable answer and reports whether the run goes on.
	skipped := func(err error) bool {
		if !errors.Is(err, ErrJudgeAnswer) || len(j.Calls) == from {
			return false
		}
		jr.Skipped = append(jr.Skipped, JudgeSkip{Key: j.Calls[len(j.Calls)-1].Key, Why: err.Error()})
		return true
	}
	finish := func(err error) (JudgeRun, error) {
		jr.Calls = append([]JudgeCall{}, j.Calls[from:]...)
		for _, c := range jr.Calls {
			jr.CostUSD += c.CostUSD
		}
		return jr, err
	}
	byName := map[string]Checkpoint{}
	for _, cp := range r.Checkpoints {
		if _, ok := byName[cp.Name]; !ok {
			byName[cp.Name] = cp
		}
	}
	soFar := func(at time.Time) []Signal {
		var out []Signal
		for _, s := range sc.Signals {
			if !s.At.After(at) {
				out = append(out, s)
			}
		}
		return out
	}
	var present []Oracle
	for _, o := range sc.Oracles {
		if _, ok := byName[o.Name]; ok {
			present = append(present, o)
		}
	}
	paired := evenly(len(present), j.PairwiseMax)
	for i, o := range present {
		cp := byName[o.Name]
		sigs := soFar(cp.At)
		if !j.PairwiseOnly && (j.Only == nil || j.Only[o.Name]) {
			res, err := j.JudgeCheckpoint(ctx, sigs, cp)
			switch {
			case skipped(err):
			case err != nil:
				return finish(err)
			default:
				jr.Checkpoints = append(jr.Checkpoints, JudgedCheckpoint{Name: o.Name, Result: res, Match: MatchJudge(res, o)})
			}
		}
		if base == nil || !paired[i] {
			continue
		}
		summary, cost, err := Baseline(ctx, base, sigs)
		jr.BaselineCostUSD += cost
		if err != nil {
			return finish(err)
		}
		pr, err := j.Pairwise(ctx, sigs, RenderView(cp), summary)
		if skipped(err) {
			continue
		}
		if err != nil {
			return finish(err)
		}
		jr.Pairwise = append(jr.Pairwise, pr)
	}
	msgs := prose(r)
	jr.Spoken = len(msgs)
	if j.PairwiseOnly {
		return finish(nil)
	}
	toned := evenly(len(msgs), j.ToneMax)
	for i, s := range msgs {
		if !toned[i] {
			continue
		}
		tone, err := j.JudgeTone(ctx, s.Spoken)
		if err != nil && !skipped(err) {
			return finish(err)
		}
		if err == nil {
			jr.Tone = append(jr.Tone, tone)
		}
		cp := checkpointFor(r, s)
		ids := []string{s.ThreadID}
		if s.ThreadID == "" {
			ids = nil
			for _, rw := range todayRows(cp.Today) {
				ids = append(ids, rw.ID)
			}
		}
		terse, verbose := ToneVariants(cp, ids)
		for _, v := range []struct{ kind, text string }{{PairTerse, terse}, {PairVerbose, verbose}} {
			if strings.TrimSpace(v.text) == "" {
				continue
			}
			pr, err := j.PairwiseTone(ctx, v.kind, s.Text, v.text, s.At)
			if skipped(err) {
				continue
			}
			if err != nil {
				return finish(err)
			}
			jr.Pairwise = append(jr.Pairwise, pr)
		}
	}
	return finish(nil)
}

// evenly picks max of n items spread evenly from the first (max 0, or at
// least n: all of them).
func evenly(n, max int) map[int]bool {
	out := map[int]bool{}
	if max <= 0 || max >= n {
		max = n
	}
	for i := 0; i < max; i++ {
		out[i*n/max] = true
	}
	return out
}

// checkpointFor is the checkpoint a message is judged against: the one it
// first appeared in, else the latest at or before it.
func checkpointFor(r Run, s said) Checkpoint {
	if s.cp >= 0 && s.cp < len(r.Checkpoints) {
		return r.Checkpoints[s.cp]
	}
	var best Checkpoint
	for _, cp := range r.Checkpoints {
		if !cp.At.After(s.At) {
			best = cp
		}
	}
	return best
}

// ApplyJudge sets a run's judge win rates on its scores.
func ApplyJudge(s *Scores, jr JudgeRun) {
	set := func(dst **float64, kind string) {
		if rate, n := WinRate(jr.Pairwise, kind); n > 0 {
			*dst = &rate
		}
	}
	set(&s.WinBaseline, PairBaseline)
	set(&s.WinTerse, PairTerse)
	set(&s.WinVerbose, PairVerbose)
}

func clamp5(v int) int {
	switch {
	case v < 1:
		return 1
	case v > 5:
		return 5
	}
	return v
}
