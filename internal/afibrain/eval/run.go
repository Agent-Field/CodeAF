package eval

import (
	"math"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// ThreadSnap is one engine thread at a checkpoint.
type ThreadSnap struct {
	ID    string `json:"id"`
	Key   string `json:"key"` // the engine's key (from triage), not the truth key
	Title string `json:"title,omitempty"`
	State string `json:"state"`
	// Slots holds current values; Superseded the values each slot had before.
	Slots      map[string]string   `json:"slots,omitempty"`
	Superseded map[string][]string `json:"superseded,omitempty"`
	// SupersededAt is when each superseded value stopped being true. With it,
	// a message spoken before the change is never counted as a leak.
	SupersededAt map[string]time.Time `json:"supersededAt,omitempty"`
	Channel      string               `json:"channel,omitempty"` // channel name, "" when unplaced
	ExpiresAt    *time.Time           `json:"expiresAt,omitempty"`
	Follows      string               `json:"follows,omitempty"` // the engine id the thread follows
}

// Checkpoint is what the person would see at one moment. A checkpoint whose
// Name matches an oracle is scored against it; any other checkpoint (a trace
// taken after every step, say) feeds the invariants and time-to-surface.
type Checkpoint struct {
	Name     string                    `json:"name"`
	At       time.Time                 `json:"at"`
	Step     int                       `json:"step"`
	Today    wire.Today                `json:"today"`
	Home     []wire.HomeItem           `json:"home,omitempty"` // the home chat so far (deduped by Seq across checkpoints)
	Rows     map[string]wire.ThreadRow `json:"rows,omitempty"` // by engine thread id
	Channels []wire.ChannelRow         `json:"channels,omitempty"`
	Proposed []string                  `json:"proposed,omitempty"` // channel names proposed and not yet answered
	Threads  map[string]ThreadSnap     `json:"threads,omitempty"`  // by engine thread id
}

// Ping is one delivered ping.
type Ping struct {
	At       time.Time `json:"at"`
	Step     int       `json:"step"`
	SignalID string    `json:"signalId"`
	ThreadID string    `json:"threadId,omitempty"`
	Text     string    `json:"text,omitempty"`
}

// Act is one thing Afi did.
type Act struct {
	At            time.Time `json:"at"`
	Type          string    `json:"type"`
	ThreadID      string    `json:"threadId,omitempty"`
	Target        string    `json:"target,omitempty"` // who or where it reaches
	Text          string    `json:"text,omitempty"`
	ReachesOthers bool      `json:"reachesOthers,omitempty"`
	AskID         string    `json:"askId,omitempty"`
	Answered      bool      `json:"answered,omitempty"` // the Ask was answered before the act
}

// AskShow is one Ask and how many times the person was shown it.
type AskShow struct {
	ID       string    `json:"id"`
	ThreadID string    `json:"threadId"`
	Question string    `json:"question"`
	At       time.Time `json:"at"` // first shown
	Shown    int       `json:"shown"`
	Answered bool      `json:"answered,omitempty"`
}

// Registers of what Afi says.
const (
	RegBrief  = "brief"
	RegUpdate = "update"
	RegReply  = "reply"
)

// Spoken is one message Afi said: a brief, an update or a reply.
type Spoken struct {
	At       time.Time `json:"at"`
	Register string    `json:"register"`
	ThreadID string    `json:"threadId,omitempty"`
	Text     string    `json:"text"`
}

// Run is one replay of a scenario, as snapshots. The runner fills it.
type Run struct {
	Scenario     *Scenario    `json:"-"`
	ScenarioName string       `json:"scenario"`
	Index        int          `json:"index"`
	Live         bool         `json:"live"`
	Checkpoints  []Checkpoint `json:"checkpoints"`
	Pings        []Ping       `json:"pings,omitempty"`
	Acts         []Act        `json:"acts,omitempty"`
	Asks         []AskShow    `json:"asks,omitempty"`
	// Spoken adds messages the home chat doesn't hold (thread posts, replies).
	Spoken []Spoken `json:"spoken,omitempty"`
	// SignalThread maps a signal id (externalId) to the engine thread key it
	// landed in; ThreadIDs maps engine keys to engine ids. A SignalThread
	// value missing from ThreadIDs is taken as an id.
	SignalThread map[string]string `json:"signalThread"`
	ThreadIDs    map[string]string `json:"threadIds"`
	// SignalStep is the step at which each signal was ingested.
	SignalStep map[string]int     `json:"signalStep,omitempty"`
	SpendUSD   float64            `json:"spendUsd"`
	SpendByDay map[string]float64 `json:"spendByDay,omitempty"` // local date → USD
	CapUSD     float64            `json:"capUsd,omitempty"`     // per day; 0 uses the scenario's
	Model      string             `json:"model"`                // the model id recorded from responses
	// Unplayed are the scenario's scripted acts that found nothing to act
	// on (no thread held a signal of their case, or it had nothing the act
	// needs): the moment the scenario scripts never happened.
	Unplayed []string `json:"unplayed,omitempty"`
}

// index resolves engine threads to truth keys for one run.
type index struct {
	run      *Run
	sigOf    map[string][]string // engine id → signal ids, sorted
	truthOf  map[string]string   // engine id → majority truth key
	byTruth  map[string][]string // truth key → engine ids, most signals first
	pingOK   map[string]bool
	loc      *time.Location
	scenario *Scenario
}

func newIndex(r *Run) *index {
	ix := &index{run: r, sigOf: map[string][]string{}, truthOf: map[string]string{}, byTruth: map[string][]string{}}
	ix.scenario = r.Scenario
	if ix.scenario == nil {
		ix.scenario = &Scenario{}
	}
	ix.loc = ix.scenario.Loc()
	ix.pingOK = ix.scenario.PingOK()
	for sid, key := range r.SignalThread {
		if id := ix.id(key); id != "" {
			ix.sigOf[id] = append(ix.sigOf[id], sid)
		}
	}
	for id, sigs := range ix.sigOf {
		sort.Strings(sigs)
		votes := map[string]int{}
		for _, s := range sigs {
			if t := ix.scenario.Truth(s); t != "" {
				votes[t]++
			}
		}
		best := ""
		for t, n := range votes {
			if best == "" || n > votes[best] || n == votes[best] && t < best {
				best = t
			}
		}
		if best != "" {
			ix.truthOf[id] = best
			ix.byTruth[best] = append(ix.byTruth[best], id)
		}
	}
	for t, ids := range ix.byTruth {
		sort.Slice(ids, func(i, j int) bool { return ix.carriesBefore(ids[i], ids[j]) })
		ix.byTruth[t] = ids
	}
	return ix
}

// carriesBefore is the tie-break order of two engine threads that carry
// one truth key: more signals first, then the one the case reached first
// (its earliest ingested signal, then its first signal id). Engine ids are
// minted at random per run, so they never decide between threads that
// differ: the same run scores the same every time. (A signal lands in one
// thread, so two threads never share a first signal id.)
func (ix *index) carriesBefore(a, b string) bool {
	sa, sb := ix.sigOf[a], ix.sigOf[b]
	if len(sa) != len(sb) {
		return len(sa) > len(sb)
	}
	if fa, fb := ix.firstStep(sa), ix.firstStep(sb); fa != fb {
		return fa < fb
	}
	if len(sa) > 0 && sa[0] != sb[0] {
		return sa[0] < sb[0]
	}
	return a < b
}

// firstStep is the earliest step at which any of sigs was ingested. A
// signal with no recorded step is left out, and a thread with none sorts
// after every recorded one; a run that records no steps leaves the signal
// ids to decide.
func (ix *index) firstStep(sigs []string) int {
	first := math.MaxInt
	for _, s := range sigs {
		if st, ok := ix.run.SignalStep[s]; ok && st < first {
			first = st
		}
	}
	return first
}

// id resolves an engine key (or id) to an engine id.
func (ix *index) id(key string) string {
	if key == "" {
		return ""
	}
	if id, ok := ix.run.ThreadIDs[key]; ok {
		return id
	}
	return key
}

// threadOfSignal is the engine id a signal landed in, "" if none.
func (ix *index) threadOfSignal(sid string) string { return ix.id(ix.run.SignalThread[sid]) }

// truth is the truth key of an engine thread, "" for a noise thread.
func (ix *index) truth(id string) string { return ix.truthOf[id] }

// engine is the engine id that carries a truth key (the one with most signals).
func (ix *index) engine(key string) string {
	if ids := ix.byTruth[key]; len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// resolve turns an oracle key ("trip" or "signal:<id>") into its engine ids.
func (ix *index) resolve(k string) []string {
	if sid, ok := strings.CutPrefix(k, "signal:"); ok {
		if id := ix.threadOfSignal(sid); id != "" {
			return []string{id}
		}
		return nil
	}
	return ix.byTruth[k]
}

func (ix *index) signals(threadID string) []string { return ix.sigOf[threadID] }

func (ix *index) day(t time.Time) string { return t.In(ix.loc).Format("2006-01-02") }

// todayRows lists every row on Today, in group order.
func todayRows(t wire.Today) []wire.ThreadRow {
	return append(append(append([]wire.ThreadRow{}, t.NeedsYou...), t.Moving...), t.StillOpen...)
}

// said is one message with the checkpoint it was first seen in.
type said struct {
	Spoken
	cp int // index into Checkpoints, -1 if after the last
}

// Prose lists what Afi said in a run: rundowns (briefs), thread rows'
// lead-ins and thread posts (updates), and Afi's chat messages (replies),
// deduped, in time order.
func Prose(r Run) []Spoken {
	out := make([]Spoken, 0)
	for _, s := range prose(r) {
		out = append(out, s.Spoken)
	}
	return out
}

func prose(r Run) []said {
	var out []said
	seen := map[int64]bool{}
	for i, cp := range r.Checkpoints {
		for _, h := range cp.Home {
			if seen[h.Seq] || h.Author == "me" {
				continue
			}
			seen[h.Seq] = true
			var reg, text string
			switch h.Type {
			case wire.HomeRundown:
				reg, text = RegBrief, h.Text
			case wire.HomeThreadRow:
				reg, text = RegUpdate, strings.TrimSpace(h.LeadIn+" "+h.Text)
			case wire.HomeMessage:
				reg, text = RegReply, h.Text
			default:
				continue
			}
			if strings.TrimSpace(text) != "" {
				out = append(out, said{Spoken{At: h.At, Register: reg, ThreadID: h.ThreadID, Text: text}, i})
			}
		}
	}
	dup := map[string]bool{}
	for _, s := range out {
		dup[s.At.String()+s.Text] = true
	}
	for _, s := range r.Spoken {
		if dup[s.At.String()+s.Text] {
			continue
		}
		cp := -1
		for i, c := range r.Checkpoints {
			if !c.At.Before(s.At) {
				cp = i
				break
			}
		}
		out = append(out, said{s, cp})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func register(name string) voice.Register {
	switch name {
	case RegBrief:
		return voice.Brief
	case RegUpdate:
		return voice.Update
	}
	return voice.Reply
}

// openState reports whether a state is open.
func openState(s string) bool {
	switch s {
	case string(ab.StateActive), string(ab.StateWaitingYou), string(ab.StateWaitingOthers), string(ab.StateScheduled):
		return true
	}
	return false
}
