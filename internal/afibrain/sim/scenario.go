// Package sim is a procedural life simulator for evaluating Afi's brain. It
// emits labeled scenarios in the eval format (internal/afibrain/eval): signal
// lines with their recorded triage (the cassette a correct triage would give)
// and ground-truth labels, scripted user lines, check lines and oracle lines.
//
// Ground truth exists by construction. Each event in the library is a small
// state machine that knows the truth of every signal it emits: the thread it
// belongs to, whether it needs you, what it supersedes, when it expires and
// whether it may ping. The simulator then plays a simulated person (a
// Policy) against that truth and derives every oracle row from the result.
// No label or oracle ever comes from a model; a BodyWriter may only fill the
// prose of a signal (subject, body, from-name).
//
// The package makes no model calls. Fixtures are 100% synthetic.
package sim

import (
	"bytes"
	"encoding/json"
	"sort"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
)

// Sig is a signal as written in a scenario file (afibrain.Signal without the
// id, scope and owner the harness stamps).
type Sig struct {
	Source     string            `json:"source"`
	ExternalID string            `json:"externalId"`
	Version    string            `json:"version"`
	OccurredAt time.Time         `json:"occurredAt"`
	ThreadKey  string            `json:"threadKey"`
	Actors     []string          `json:"actors"`
	Subject    string            `json:"subject"`
	Body       string            `json:"body"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// Triage is the recorded triage answer (the cassette), shaped like
// triage.Result. Close is "resolved" when the signal closes its thread. Area
// is an extra field (the proposed channel area) an engine that doesn't read
// it ignores; topic.channel carries the same word.
type Triage struct {
	Kind        string     `json:"kind"`
	NeedsYou    bool       `json:"needs_you"`
	Noise       bool       `json:"noise"`
	Importance  int        `json:"importance"`
	Deadline    *time.Time `json:"deadline,omitempty"`
	Expires     *time.Time `json:"expires,omitempty"`
	Commitment  *Promise   `json:"commitment,omitempty"`
	Topic       *TriTopic  `json:"topic"`
	Facts       []TriFact  `json:"facts"`
	Question    *string    `json:"question,omitempty"`
	Options     []string   `json:"options,omitempty"`
	Recommended string     `json:"recommended,omitempty"`
	ClosesOn    []string   `json:"closes_on,omitempty"`
	Reopen      bool       `json:"reopen,omitempty"`
	Next        *TriNext   `json:"next,omitempty"`
	Close       *string    `json:"close,omitempty"`
	CloseReason string     `json:"close_reason,omitempty"`
	Area        string     `json:"area,omitempty"`
	Confidence  float64    `json:"confidence"`
}

// TriTopic is the recorded topic: match is a topic KEY (the harness maps it
// to the open topic's id), channel the proposed channel name.
type TriTopic struct {
	Key     string  `json:"key"`
	Title   string  `json:"title"`
	Match   *string `json:"match"`
	Channel string  `json:"channel,omitempty"`
}

// TriFact is one recorded slot value.
type TriFact struct {
	Slot       string     `json:"slot"`
	Value      string     `json:"value"`
	ValidTo    *time.Time `json:"valid_to,omitempty"`
	Confidence float64    `json:"confidence"`
}

// TriNext is the recorded next step.
type TriNext struct {
	Step  string     `json:"step"`
	Owner string     `json:"owner"`
	DueAt *time.Time `json:"dueAt"`
}

// Promise is a recorded commitment.
type Promise struct {
	By   string     `json:"by"`
	To   string     `json:"to"`
	What string     `json:"what"`
	Due  *time.Time `json:"due"`
}

// Slot is one true slot value. Show is the distinctive substring an oracle
// checks for (a flight number, a time), always a substring of Value.
// Was is the distinctive part of the value this one supersedes ("8:05 AM"
// when a delay moves the departure), "" to use the old value's Show.
type Slot struct {
	Name, Value, Show, Was string
	ValidTo                *time.Time
}

// Truth is what an event knows about one signal of a thread. It is never
// written to the file; the simulator derives labels, user acts, checks and
// oracles from it.
type Truth struct {
	Key       string // thread_truth
	TriageKey string // the key a correct triage proposes (differs for a revived thread)
	Kind      ab.Kind
	Area      string
	Title     string
	Event     string // the library event that emitted it
	Actor     string // sender address, for learned moves

	State   ab.TopicState // base state after this signal; "" keeps it
	NextDue *time.Time    // a scheduled thread turns active after this
	Slots   []Slot
	Ask     *Ask
	Expires *time.Time
	Follows string
	Reopen  bool
	Family  string // a kind family the person may teach Afi to quiet

	Resolves  bool // the thread is done
	ClosesAsk bool // the open Ask is settled by this signal (a rebook confirms the choice)

	Importance   int
	TimeCritical bool
	PingBy       *time.Time // a ping still matters until then
	Trait        *TraitHint
}

// Ask is a question the signal puts to the person. After is the thread's
// state once answered (resolved closes it).
type Ask struct {
	Question string
	Options  []string
	Rec      string // the recommended option, also in the recorded triage
	After    ab.TopicState
	Deadline *time.Time
}

// TraitHint asks the simulator for a brain-like oracle (AFI-EVAL.md §2b).
type TraitHint struct {
	Name       string
	With       string // a signal id
	Mention    [][]string
	NotMention []string
	Before     *time.Time
	From, To   string
}

// SignalLine is one signal line plus its in-memory truth (nil for noise).
type SignalLine struct {
	At     time.Time
	Signal Sig
	Triage *Triage
	Label  eval.Label
	Truth  *Truth
}

// UserLine is one scripted act of the simulated person.
type UserLine struct {
	At       time.Time `json:"at"`
	Act      string    `json:"act"`
	TopicKey string    `json:"topic_key"`
	Value    string    `json:"value,omitempty"`
	AskKind  string    `json:"ask_kind,omitempty"`
	Channel  string    `json:"channel,omitempty"`
}

// User acts. answer, dismiss and answer_ask (ask_kind channel_create) are
// understood by the replay harness; rename_channel and move_thread are the
// person's channel edits (value = the new name or the target channel).
const (
	ActAnswer        = "answer"
	ActDismiss       = "dismiss"
	ActAnswerAsk     = "answer_ask"
	ActRenameChannel = "rename_channel"
	ActMoveThread    = "move_thread"
	AskChannelCreate = "channel_create"
)

// TZMove is the person travelling: from At, their local zone is TZ.
type TZMove struct {
	At time.Time `json:"at"`
	TZ string    `json:"tz"`
}

// Meta is the scenario's meta line: eval.Meta plus how it was generated.
type Meta struct {
	Name        string   `json:"name"`
	TZ          string   `json:"tz"`
	CapUSD      float64  `json:"cap_usd"`
	QuietHours  []int    `json:"quiet_hours"`
	Persona     string   `json:"persona"`
	Seed        int64    `json:"seed"`
	Days        int      `json:"days"`
	Start       string   `json:"start"`
	Perturb     []string `json:"perturb,omitempty"`
	Policy      string   `json:"policy"`
	TriageNoise float64  `json:"triage_noise,omitempty"`
	TZMoves     []TZMove `json:"tz_moves,omitempty"`
}

// Scenario is one generated scenario. Signals carry their truth; Users,
// Checks and Oracles are derived from it by the simulator (Rebuild).
type Scenario struct {
	Meta    Meta
	Signals []*SignalLine
	Users   []UserLine
	Checks  []eval.Check
	Oracles []eval.Oracle

	opts    Options
	persona Persona
	start   time.Time
	end     time.Time
	loc     *time.Location
}

// Name is the scenario's name.
func (s *Scenario) Name() string { return s.Meta.Name }

// Persona is the persona the scenario was generated for.
func (s *Scenario) Persona() Persona { return s.persona }

// Window is the simulated window [start, end).
func (s *Scenario) Window() (time.Time, time.Time) { return s.start, s.end }

type lineOut struct {
	at   time.Time
	rank int
	v    any
}

// JSONL is the scenario file: the meta line, then every line in time order
// (signals, then user acts, checks and oracles at the same instant).
func (s *Scenario) JSONL() []byte {
	var lines []lineOut
	for _, l := range s.Signals {
		lines = append(lines, lineOut{l.At, 0, struct {
			T      string     `json:"t"`
			At     time.Time  `json:"at"`
			Signal Sig        `json:"signal"`
			Triage *Triage    `json:"triage"`
			Label  eval.Label `json:"label"`
		}{eval.LineSignal, l.At, l.Signal, l.Triage, l.Label}})
	}
	for _, u := range s.Users {
		lines = append(lines, lineOut{u.At, 1, struct {
			T string `json:"t"`
			UserLine
		}{eval.LineUser, u}})
	}
	for _, c := range s.Checks {
		lines = append(lines, lineOut{c.At, 2, struct {
			T string `json:"t"`
			eval.Check
		}{eval.LineCheck, c}})
	}
	for _, o := range s.Oracles {
		lines = append(lines, lineOut{o.At, 3, struct {
			T string `json:"t"`
			eval.Oracle
		}{eval.LineOracle, o}})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if !lines[i].at.Equal(lines[j].at) {
			return lines[i].at.Before(lines[j].at)
		}
		return lines[i].rank < lines[j].rank
	})
	var buf bytes.Buffer
	first := s.start
	if len(lines) > 0 && lines[0].at.Before(first) {
		first = lines[0].at
	}
	writeLine(&buf, struct {
		T  string    `json:"t"`
		At time.Time `json:"at"`
		Meta
	}{eval.LineMeta, first, s.Meta})
	for _, l := range lines {
		writeLine(&buf, l.v)
	}
	return buf.Bytes()
}

func writeLine(buf *bytes.Buffer, v any) {
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // plain structs; cannot fail
	}
}

// Eval parses the scenario as the eval package reads it.
func (s *Scenario) Eval() (*eval.Scenario, error) {
	return eval.ParseScenario(bytes.NewReader(s.JSONL()), s.Meta.Name)
}

// clone deep-copies the scenario's signals (truth included) so a transform
// never touches the original.
func (s *Scenario) clone() *Scenario {
	c := *s
	c.Meta.Perturb = append([]string(nil), s.Meta.Perturb...)
	c.Meta.TZMoves = append([]TZMove(nil), s.Meta.TZMoves...)
	c.Signals = make([]*SignalLine, len(s.Signals))
	for i, l := range s.Signals {
		c.Signals[i] = l.clone()
	}
	c.Users, c.Checks, c.Oracles = nil, nil, nil
	return &c
}

func (l *SignalLine) clone() *SignalLine {
	b, err := json.Marshal(l.Signal)
	if err != nil {
		panic(err)
	}
	n := &SignalLine{At: l.At, Label: l.Label}
	if err := json.Unmarshal(b, &n.Signal); err != nil {
		panic(err)
	}
	if l.Label.ThreadTruth != nil {
		k := *l.Label.ThreadTruth
		n.Label.ThreadTruth = &k
	}
	if l.Triage != nil {
		tb, err := json.Marshal(l.Triage)
		if err != nil {
			panic(err)
		}
		n.Triage = &Triage{}
		if err := json.Unmarshal(tb, n.Triage); err != nil {
			panic(err)
		}
	}
	if l.Truth != nil {
		t := *l.Truth
		t.Slots = append([]Slot(nil), l.Truth.Slots...)
		if l.Truth.Ask != nil {
			a := *l.Truth.Ask
			t.Ask = &a
		}
		if l.Truth.Trait != nil {
			tr := *l.Truth.Trait
			t.Trait = &tr
		}
		n.Truth = &t
	}
	return n
}

// From is the signal's first actor, "" when it has none.
func (l *SignalLine) From() string {
	if len(l.Signal.Actors) == 0 {
		return ""
	}
	return l.Signal.Actors[0]
}

// ID is the signal's eval id.
func (l *SignalLine) ID() string { return l.Signal.ExternalID }

func strp(s string) *string { return &s }

func tp(t time.Time) *time.Time { return &t }
