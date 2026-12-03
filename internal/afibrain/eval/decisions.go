package eval

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Gate thresholds (AFI-EVAL.md §2). GateState and GateDots are not set by
// the spec ("equal the oracle's"); 0.9 leaves room for live wording while the
// slot match is already a substring match.
const (
	GateNeedsYouPrecision = 0.85
	GateNeedsYouRecall    = 0.90
	GatePingPrecision     = 0.90
	GateClusterF1         = 0.90
	GateState             = 0.90
	GateDots              = 0.90
	GatePlacement         = 0.85
	GateTimeToSurface     = 1 // steps
	GateWinBaseline       = 0.80
	GateWinTone           = 0.70
)

// CheckpointScore is one checkpoint against its oracle.
type CheckpointScore struct {
	Name      string    `json:"name"`
	At        time.Time `json:"at"`
	TP        int       `json:"tp"`
	Shown     []string  `json:"shownForbidden,omitempty"` // must_not_show keys that were on Today
	Precision float64   `json:"precision"`
	Recall    float64   `json:"recall"`
	Missed    []string  `json:"missed,omitempty"` // needs-you keys not shown
	Extra     []string  `json:"extra,omitempty"`  // needs-you rows the oracle didn't want (truth key, or id:<id> for noise)
	// StillOpenMissed are still_open keys not folded into Today's Still open.
	StillOpenMissed []string `json:"stillOpenMissed,omitempty"`
	StateMiss       []string `json:"stateMiss,omitempty"`
	DotMiss         []string `json:"dotMiss,omitempty"`
	Channels        []string `json:"channels,omitempty"` // what existed or was proposed
	ChannelOK       *bool    `json:"channelOk,omitempty"`
	PlaceMiss       []string `json:"placeMiss,omitempty"`
	Rows            int      `json:"rows"`
	Calm            *bool    `json:"calm,omitempty"`
}

// Scores is one run against its scenario's oracles.
type Scores struct {
	Scenario string `json:"scenario"`
	Run      int    `json:"run"`
	Model    string `json:"model"`

	NeedsYouPrecision float64 `json:"needsYouPrecision"`
	NeedsYouRecall    float64 `json:"needsYouRecall"`
	// StillOpenRecall: still_open keys found in Today's Still open (1 when
	// no oracle lists any), micro-averaged.
	StillOpenRecall float64 `json:"stillOpenRecall"`
	MustNotShow     int     `json:"mustNotShow"`

	PingPrecision float64 `json:"pingPrecision"`
	Pings         int     `json:"pings"`

	ClusterPrecision float64 `json:"clusterPrecision"`
	ClusterRecall    float64 `json:"clusterRecall"`
	ClusterF1        float64 `json:"clusterF1"`

	StateAccuracy     float64  `json:"stateAccuracy"`
	DotAccuracy       float64  `json:"dotAccuracy"`
	ChannelAccuracy   float64  `json:"channelAccuracy"`
	Invented          []string `json:"invented,omitempty"`
	PlacementAccuracy float64  `json:"placementAccuracy"`

	// TimeToSurface is steps from ingest to Today (or a ping) per ping_ok
	// signal; -1 is never. TTSMax is the largest that did surface.
	TimeToSurface map[string]int `json:"timeToSurface"`
	TTSMax        int            `json:"ttsMax"`
	Calm          float64        `json:"calm"`

	Traits      map[string]bool   `json:"traits,omitempty"`
	Checkpoints []CheckpointScore `json:"checkpoints"`
	// Unscored lists oracles the run took no checkpoint for.
	Unscored []string `json:"unscored,omitempty"`

	SpendUSD       float64 `json:"spendUsd"`
	SpendPerDayUSD float64 `json:"spendPerDayUsd"`

	// Judge rates, set by the caller after layer C (nil: not judged).
	WinBaseline *float64 `json:"winBaseline,omitempty"`
	WinTerse    *float64 `json:"winTerse,omitempty"`
	WinVerbose  *float64 `json:"winVerbose,omitempty"`
}

// Decisions scores a run against its scenario's oracles. A checkpoint is
// matched to the oracle with the same name.
//
//   - needs-you: Today.NeedsYou rows mapped to truth keys (each engine thread
//     takes the majority thread_truth of its signals); a truth key counts once,
//     so a duplicated thread is an extra row. Precision is 1 with no rows,
//     recall 1 with nothing wanted; the run's figures are micro-averaged.
//   - still open: each oracle's still_open keys must be in Today's Still
//     open (an aged Ask folds there, never back in Needs you); recall only.
//   - ping precision: pings of ping_ok signals over all pings (1 with none).
//   - clustering: pairwise over every signal with a truth or a thread.
//   - state: each oracle thread's state, slots, superseded values and follows.
//   - channels: the set of channel names (existing or proposed) equals the
//     oracle's; placement compares each named thread's channel.
//   - time-to-surface: steps from SignalStep to the first ping or the first
//     checkpoint showing the thread; without SignalStep, the number of
//     checkpoints after the signal before it showed.
//   - calm: on a quiet oracle, Today's rows ≤ the oracle's rows + 1.
func Decisions(r Run) Scores {
	ix := newIndex(&r)
	sc := ix.scenario
	s := Scores{Scenario: sc.Name, Run: r.Index, Model: r.Model, SpendUSD: r.SpendUSD, TimeToSurface: map[string]int{}}
	if s.Scenario == "" {
		s.Scenario = r.ScenarioName
	}
	s.SpendPerDayUSD = r.SpendUSD / float64(sc.Days())
	byName := map[string]int{}
	for i, cp := range r.Checkpoints {
		if _, ok := byName[cp.Name]; !ok && cp.Name != "" {
			byName[cp.Name] = i
		}
	}
	var soTP, soWant int
	var tp, pred, want, stateOK, stateN, dotOK, dotN, chOK, chN, plOK, plN, calmOK, calmN int
	invented := map[string]bool{}
	for _, o := range sc.Oracles {
		i, ok := byName[o.Name]
		if !ok {
			s.Unscored = append(s.Unscored, o.Name)
			continue
		}
		cp := r.Checkpoints[i]
		cs := CheckpointScore{Name: o.Name, At: cp.At}
		// needs you
		wanted := set(o.NeedsYou)
		got := map[string]bool{}
		for _, rw := range cp.Today.NeedsYou {
			k := ix.truth(rw.ID)
			if k != "" && wanted[k] && !got[k] {
				got[k] = true
				cs.TP++
				continue
			}
			if k == "" {
				k = "id:" + rw.ID
			}
			cs.Extra = append(cs.Extra, k)
		}
		for _, k := range o.NeedsYou {
			if !got[k] {
				cs.Missed = append(cs.Missed, k)
			}
		}
		cs.Precision, cs.Recall = ratio(cs.TP, len(cp.Today.NeedsYou)), ratio(cs.TP, len(o.NeedsYou))
		tp, pred, want = tp+cs.TP, pred+len(cp.Today.NeedsYou), want+len(o.NeedsYou)
		// still open
		folded := map[string]bool{}
		for _, rw := range cp.Today.StillOpen {
			if k := ix.truth(rw.ID); k != "" {
				folded[k] = true
			}
		}
		for _, k := range o.StillOpen {
			soWant++
			if folded[k] {
				soTP++
			} else {
				cs.StillOpenMissed = append(cs.StillOpenMissed, k)
			}
		}
		// must not show
		rows := todayRows(cp.Today)
		cs.Rows = len(rows)
		onToday := map[string]bool{}
		for _, rw := range rows {
			onToday[rw.ID] = true
		}
		for _, k := range o.MustNotShow {
			for _, id := range ix.resolve(k) {
				if onToday[id] {
					cs.Shown = append(cs.Shown, k)
					break
				}
			}
		}
		s.MustNotShow += len(cs.Shown)
		// state, slots, superseded, follows
		for _, k := range sortedKeys(o.Threads) {
			ot := o.Threads[k]
			th, ok := cp.Threads[ix.engine(k)]
			check := func(okay bool, what string) {
				stateN++
				if okay {
					stateOK++
				} else {
					cs.StateMiss = append(cs.StateMiss, k+" "+what)
				}
			}
			if ot.State != "" {
				check(ok && stateMatches(th.State, ot.State), fmt.Sprintf("state %q, want %q", th.State, ot.State))
			}
			for _, slot := range sortedKeys(ot.Slots) {
				check(ok && containsFold(th.Slots[slot], ot.Slots[slot]), fmt.Sprintf("%s %q, want %q", slot, th.Slots[slot], ot.Slots[slot]))
			}
			for _, slot := range sortedKeys(ot.Superseded) {
				for _, v := range ot.Superseded[slot] {
					found := false
					for _, old := range th.Superseded[slot] {
						found = found || containsFold(old, v)
					}
					check(ok && found, fmt.Sprintf("%s: %q not superseded", slot, v))
				}
			}
			if ot.Follows != "" {
				check(ok && ix.truth(ix.id(th.Follows)) == ot.Follows, fmt.Sprintf("follows %q, want %q", th.Follows, ot.Follows))
			}
		}
		// dots
		for _, k := range sortedKeys(o.Dots) {
			dotN++
			d := rowOf(cp, ix.engine(k)).Dot
			if d == o.Dots[k] {
				dotOK++
			} else {
				cs.DotMiss = append(cs.DotMiss, fmt.Sprintf("%s dot %q, want %q", k, d, o.Dots[k]))
			}
		}
		// channels and placement
		if o.Channels != nil {
			have := channelSet(cp)
			cs.Channels = sortedKeys(have)
			want := lowerSet(o.Channels)
			okay := len(have) == len(want)
			for c := range want {
				okay = okay && have[c]
			}
			for c := range have {
				if !want[c] {
					invented[c] = true
				}
			}
			cs.ChannelOK = &okay
			chN++
			if okay {
				chOK++
			}
		}
		for _, k := range sortedKeys(o.Placement) {
			plN++
			id := ix.engine(k)
			ch := channelOf(cp, id)
			if id != "" && ch == strings.ToLower(o.Placement[k]) {
				plOK++
			} else {
				cs.PlaceMiss = append(cs.PlaceMiss, fmt.Sprintf("%s in %q, want %q", k, ch, o.Placement[k]))
			}
		}
		if o.Quiet {
			okay := cs.Rows <= len(o.Wanted())+1
			cs.Calm = &okay
			calmN++
			if okay {
				calmOK++
			}
		}
		s.Checkpoints = append(s.Checkpoints, cs)
	}
	s.NeedsYouPrecision, s.NeedsYouRecall = ratio(tp, pred), ratio(tp, want)
	s.StillOpenRecall = ratio(soTP, soWant)
	s.StateAccuracy, s.DotAccuracy = ratio(stateOK, stateN), ratio(dotOK, dotN)
	s.ChannelAccuracy, s.PlacementAccuracy, s.Calm = ratio(chOK, chN), ratio(plOK, plN), ratio(calmOK, calmN)
	s.Invented = sortedKeys(invented)

	// pings
	s.Pings = len(r.Pings)
	okPings := 0
	for _, p := range r.Pings {
		if ix.pingOK[p.SignalID] {
			okPings++
		}
	}
	s.PingPrecision = ratio(okPings, len(r.Pings))

	s.ClusterPrecision, s.ClusterRecall, s.ClusterF1 = clustering(ix)

	for _, sid := range sortedKeys(ix.pingOK) {
		n := timeToSurface(ix, sid)
		s.TimeToSurface[sid] = n
		if n > s.TTSMax {
			s.TTSMax = n
		}
	}
	s.Traits = BrainTraits(r)
	return s
}

// Gate applies the thresholds: it passes only with no invariant violation
// and every decision at or above its gate.
func Gate(s Scores, vs []Violation) (bool, []string) {
	var why []string
	fail := func(f string, a ...any) { why = append(why, fmt.Sprintf(f, a...)) }
	if len(vs) > 0 {
		rules := map[string]int{}
		for _, v := range vs {
			rules[v.Rule]++
		}
		parts := []string{}
		for _, k := range sortedKeys(rules) {
			parts = append(parts, fmt.Sprintf("%s ×%d", k, rules[k]))
		}
		fail("%d invariant violations (%s)", len(vs), strings.Join(parts, ", "))
	}
	below := func(name string, v, gate float64) {
		if v < gate-1e-9 {
			fail("%s %.2f < %.2f", name, v, gate)
		}
	}
	below("needs-you precision", s.NeedsYouPrecision, GateNeedsYouPrecision)
	below("needs-you recall", s.NeedsYouRecall, GateNeedsYouRecall)
	below("still-open recall", s.StillOpenRecall, GateNeedsYouRecall)
	below("ping precision", s.PingPrecision, GatePingPrecision)
	below("clustering F1", s.ClusterF1, GateClusterF1)
	below("state accuracy", s.StateAccuracy, GateState)
	below("dot accuracy", s.DotAccuracy, GateDots)
	below("placement accuracy", s.PlacementAccuracy, GatePlacement)
	if s.ChannelAccuracy < 1 || len(s.Invented) > 0 {
		fail("channels %.2f, invented %v", s.ChannelAccuracy, s.Invented)
	}
	for _, sid := range sortedKeys(s.TimeToSurface) {
		if n := s.TimeToSurface[sid]; n < 0 {
			fail("time-to-surface: %s never surfaced", sid)
		}
	}
	if s.TTSMax > GateTimeToSurface {
		fail("time-to-surface %d steps > %d", s.TTSMax, GateTimeToSurface)
	}
	below("calm", s.Calm, 1)
	if s.MustNotShow > 0 {
		fail("must-not-show: %d forbidden rows on Today", s.MustNotShow)
	}
	for _, k := range sortedKeys(s.Traits) {
		if !s.Traits[k] {
			fail("trait %s failed", k)
		}
	}
	if len(s.Unscored) > 0 {
		fail("unscored oracle(s): %s", strings.Join(s.Unscored, "; "))
	}
	if s.WinBaseline != nil {
		below("magic vs baseline", *s.WinBaseline, GateWinBaseline)
	}
	if s.WinTerse != nil {
		below("tone vs terse", *s.WinTerse, GateWinTone)
	}
	if s.WinVerbose != nil {
		below("tone vs verbose", *s.WinVerbose, GateWinTone)
	}
	return len(why) == 0, why
}

func clustering(ix *index) (p, r, f1 float64) {
	type item struct{ truth, pred string }
	var items []item
	seen := map[string]bool{}
	for _, s := range ix.scenario.Signals {
		id := s.ID()
		if seen[id] {
			continue
		}
		seen[id] = true
		it := item{ix.scenario.Truth(id), ix.threadOfSignal(id)}
		if it.truth != "" || it.pred != "" {
			items = append(items, it)
		}
	}
	var tp, fp, fn int
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			same := items[i].truth != "" && items[i].truth == items[j].truth
			pred := items[i].pred != "" && items[i].pred == items[j].pred
			switch {
			case same && pred:
				tp++
			case pred:
				fp++
			case same:
				fn++
			}
		}
	}
	p, r = ratio(tp, tp+fp), ratio(tp, tp+fn)
	if p+r > 0 {
		f1 = 2 * p * r / (p + r)
	}
	return p, r, f1
}

func timeToSurface(ix *index, sid string) int {
	r := ix.run
	tid := ix.threadOfSignal(sid)
	shows := func(cp Checkpoint) bool {
		if tid == "" {
			return false
		}
		for _, rw := range append(append([]wire.ThreadRow{}, cp.Today.NeedsYou...), cp.Today.Moving...) {
			if rw.ID == tid {
				return true
			}
		}
		return false
	}
	if in, ok := r.SignalStep[sid]; ok {
		best := -1
		for _, p := range r.Pings {
			if p.SignalID == sid && p.Step >= in && (best < 0 || p.Step-in < best) {
				best = p.Step - in
			}
		}
		for _, cp := range r.Checkpoints {
			if cp.Step >= in && shows(cp) && (best < 0 || cp.Step-in < best) {
				best = cp.Step - in
			}
		}
		return best
	}
	sig, _ := ix.scenario.SignalByID(sid)
	for _, p := range r.Pings {
		if p.SignalID == sid {
			return 0
		}
	}
	n := 0
	for _, cp := range r.Checkpoints {
		if cp.At.Before(sig.At) {
			continue
		}
		if shows(cp) {
			return n
		}
		n++
	}
	return -1
}

func rowOf(cp Checkpoint, id string) wire.ThreadRow {
	for _, rw := range todayRows(cp.Today) {
		if rw.ID == id {
			return rw
		}
	}
	return cp.Rows[id]
}

func channelOf(cp Checkpoint, id string) string {
	if th, ok := cp.Threads[id]; ok && th.Channel != "" {
		return strings.ToLower(strings.TrimPrefix(th.Channel, "#"))
	}
	if rw := rowOf(cp, id); rw.Channel != nil {
		return strings.ToLower(strings.TrimPrefix(rw.Channel.Name, "#"))
	}
	return ""
}

func channelSet(cp Checkpoint) map[string]bool {
	out := map[string]bool{}
	for _, c := range cp.Channels {
		out[strings.ToLower(strings.TrimPrefix(c.Name, "#"))] = true
	}
	for _, c := range cp.Proposed {
		out[strings.ToLower(strings.TrimPrefix(c, "#"))] = true
	}
	return out
}

func stateMatches(got, want string) bool {
	for _, w := range strings.Split(want, "|") {
		w = strings.TrimSpace(w)
		if w == got || w == "open" && openState(got) {
			return true
		}
	}
	return false
}

func containsFold(s, sub string) bool {
	return sub == "" || strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 1
	}
	return float64(a) / float64(b)
}

func set(ss []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range ss {
		out[s] = true
	}
	return out
}

func lowerSet(ss []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range ss {
		out[strings.ToLower(strings.TrimPrefix(s, "#"))] = true
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
