package run

// replay.go is the replay harness for the Dot week fixture (t-brain-7): it
// steps a fresh brain through a JSONL week on a virtual clock, with recorded
// triage answers and scripted user answers, and measures what the person
// would have seen.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Replay line kinds.
const (
	LineSignal = "signal"
	LineUser   = "user"
	LineCheck  = "check"
	// LineOracle is the eval's moment: a step, then (with ReplayOptions.Eval)
	// a checkpoint with the oracle's name.
	LineOracle = "oracle"
)

// Scripted user acts.
const (
	// ActAnswer answers the open question on the topic_key's thread.
	ActAnswer = "answer"
	// ActAnswerAsk answers the oldest open Ask of ask_kind (any kind when
	// empty), on the topic_key's thread when one is named:
	// {"t":"user","act":"answer_ask","ask_kind":"channel_create","value":"yes"}.
	ActAnswerAsk = "answer_ask"
	// ActDismiss dismisses the topic_key's open thread (the brain's
	// afi.thread.act dismiss).
	ActDismiss = "dismiss"
	// ActAcceptChannel says yes to the pending channel proposal named value.
	ActAcceptChannel = "accept_channel"
	// ActRenameChannel renames the line's channel to Value (the person's
	// name wins and is learned); ActMoveThread moves the topic_key's open
	// thread into the channel named Value (the move is learned).
	ActRenameChannel = "rename_channel"
	ActMoveThread    = "move_thread"
)

// Label is a signal's ground truth in the fixture.
type Label struct {
	TopicKey     string `json:"topic_key"`
	NeedsYou     bool   `json:"needs_you"`
	AskNeeded    bool   `json:"ask_needed"`
	RulesDrop    bool   `json:"rules_drop"`
	NoTopic      bool   `json:"no_topic"`
	Supersedes   string `json:"supersedes"`
	Redact       string `json:"redact"`
	TimeCritical bool   `json:"time_critical"`
	PingOK       bool   `json:"ping_ok"`
	Resolves     bool   `json:"resolves"`
	// ThreadTruth is the true case the signal belongs to (the simulator's
	// label); a scripted act on a case key finds its thread through the
	// signals labeled with it.
	ThreadTruth *string `json:"thread_truth"`
}

// Line is one fixture line: a signal with its recorded triage and label, a
// scripted user act, or a check.
type Line struct {
	T      string          `json:"t"`
	At     time.Time       `json:"at"`
	Signal *ab.Signal      `json:"signal,omitempty"`
	Triage json.RawMessage `json:"triage,omitempty"`
	Label  Label           `json:"label"`
	// user
	Act      string `json:"act,omitempty"`
	TopicKey string `json:"topic_key,omitempty"`
	AskKind  string `json:"ask_kind,omitempty"`
	Value    string `json:"value,omitempty"`
	// Channel is the channel a rename_channel line renames (Value is the
	// new name).
	Channel string `json:"channel,omitempty"`
	// check
	Name   string         `json:"name,omitempty"`
	Expect map[string]any `json:"expect,omitempty"`
}

// LoadLines reads a replay JSONL file, sorted by time (file order breaks ties).
func LoadLines(path string) ([]Line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Line
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; sc.Scan(); n++ {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var l Line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, fmt.Errorf("afibrain: replay line %d: %w", n, err)
		}
		if l.T == LineSignal && l.Signal == nil {
			return nil, fmt.Errorf("afibrain: replay line %d: a signal line without a signal", n)
		}
		out = append(out, l)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// ReplaySource serves one source's fixture signals in time order: a poll
// returns every signal due by the clock after the cursor (an index).
type ReplaySource struct {
	name  string
	sigs  []ab.Signal
	clock func() time.Time
}

// NewReplaySources splits the fixture's signals by source, one ReplaySource each.
func NewReplaySources(lines []Line, clock func() time.Time) []*ReplaySource {
	by := map[string]*ReplaySource{}
	var order []string
	for _, l := range lines {
		if l.T != LineSignal {
			continue
		}
		sig := *l.Signal
		if sig.OccurredAt.IsZero() {
			sig.OccurredAt = l.At
		}
		s, ok := by[sig.Source]
		if !ok {
			s = &ReplaySource{name: sig.Source, clock: clock}
			by[sig.Source] = s
			order = append(order, sig.Source)
		}
		s.sigs = append(s.sigs, sig)
	}
	out := make([]*ReplaySource, 0, len(order))
	for _, n := range order {
		out = append(out, by[n])
	}
	return out
}

// Name is the source name.
func (s *ReplaySource) Name() string { return s.name }

// Poll returns the signals due by the clock after the cursor.
func (s *ReplaySource) Poll(_ context.Context, cursor string) ([]ab.Signal, string, error) {
	i := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil {
			return nil, "", fmt.Errorf("afibrain: replay cursor %q", cursor)
		}
		i = n
	}
	now := s.clock()
	j := i
	for j < len(s.sigs) && !s.sigs[j].OccurredAt.After(now) {
		j++
	}
	return append([]ab.Signal(nil), s.sigs[i:j]...), strconv.Itoa(j), nil
}

// ReplayOptions tune RunReplay.
type ReplayOptions struct {
	// Dir holds the replay's brain; empty makes a temporary one, removed after.
	Dir string
	// Loc is the person's zone; default America/Toronto (the fixture's).
	Loc *time.Location
	// Real records a missing cassette when AFI_REPLAY_RECORD=1 (the end wave,
	// on a machine with a model key). Without it the fixture's recorded
	// triage answers are the cassette.
	Real triage.Completer
	// CapUSD is the daily budget (default DefaultCapUSD).
	CapUSD float64
	// QuietHours are the person's (default policy.DefaultQuietHours).
	QuietHours policy.Window
	// Rates is the triage price the replay books spend at: the fixture's
	// recorded answers cost their token estimate at Rates and report
	// Rates.Model, and a cassette's replay is reserved at Rates (its answers
	// keep the model and cost each line recorded). Zero rates replay as a
	// recording: model "recorded", nothing spent. A recording of the real
	// model is priced at Real's rates. The caller supplies them (afieval's
	// flags); the build names no model or price.
	Rates triage.Rates
	// ExtraLines are played as if they were in the fixture (at their own
	// time, after the fixture's lines at the same time): a gate can script
	// an act the fixture predates without editing it.
	ExtraLines []Line
	// Eval, when set, is filled with the run's snapshots for the eval
	// package (eval.Run): checkpoints, pings, acts, asks, spend and speech.
	Eval *eval.Run
	// Live, when set, triages every kept signal on a real model (layer B):
	// its answers go to disposal raw, as the host's live triage sends them
	// (no recorded key is translated), and no cassette or recorded answer
	// is read. Rates is then ignored; Live prices its own calls.
	Live triage.Completer
	// LiveExport, with Live, is a file the fixture is written to with each
	// signal's recorded triage replaced by the live model's answer (a match
	// naming an open topic's id rewritten to that topic's key, which a
	// recorded replay translates back): the live run, replayable offline.
	LiveExport string
}

// Check is one evaluated fixture check.
type Check struct {
	Name   string    `json:"name"`
	At     time.Time `json:"at"`
	Pass   bool      `json:"pass"`
	Detail string    `json:"detail,omitempty"`
}

// Metrics is what a replay measured.
type Metrics struct {
	Signals       int     `json:"signals"`
	Dropped       int     `json:"dropped"`
	Triaged       int     `json:"triaged"`
	ThreadsOpened int     `json:"threadsOpened"`
	HomeRows      int     `json:"homeRows"`
	Pings         int     `json:"pings"`
	PingsMaxDay   int     `json:"pingsMaxDay"`
	SpendUSD      float64 `json:"spendUsd"`
	// SupersededLeaks counts home rows whose lead-in repeats a superseded value.
	SupersededLeaks int `json:"supersededLeaks"`
	// LintViolations counts lead-ins voice.LintProse (update register) refuses.
	LintViolations int `json:"lintViolations"`
	// Nags counts home rows for a thread whose facts and open asks had not
	// changed since its previous row.
	Nags int `json:"nags"`
	// Unplayed lists the scripted acts that found nothing to act on.
	Unplayed []string `json:"unplayed,omitempty"`
	// RulesLeaks counts model calls for signals labeled rules_drop.
	RulesLeaks int `json:"rulesLeaks"`
	// NoTopicLeaks counts no_topic signals linked to a thread.
	NoTopicLeaks int `json:"noTopicLeaks"`
	// RedactLeaks counts labeled secrets that survived in a stored body.
	RedactLeaks int `json:"redactLeaks"`
	// AsksOpened and AsksNeeded give ask precision (question asks only).
	AsksOpened   int     `json:"asksOpened"`
	AsksNeeded   int     `json:"asksNeeded"`
	AskPrecision float64 `json:"askPrecision"`
	// Channels are the channels that exist at the end; Proposed are the
	// channel names asked about and still pending.
	Channels []string `json:"channels"`
	Proposed []string `json:"proposed"`
	Checks   []Check  `json:"checks"`
	// Texts is everything Afi said, in time order, for the tone eval.
	Texts []SpokenText `json:"texts"`
}

// Spoken text kinds.
const (
	// TextLeadIn is the line above a home-chat thread row (an update).
	TextLeadIn = "lead_in"
	// TextPost is Afi's post on a thread (an update).
	TextPost = "post"
	// TextAsk is a question put to the person on a thread.
	TextAsk = "ask"
)

// SpokenText is one thing Afi said: when, on which thread, and the words.
type SpokenText struct {
	At       time.Time `json:"at"`
	ThreadID string    `json:"threadId"`
	Kind     string    `json:"kind"`
	Text     string    `json:"text"`
}

// Failed lists the checks that did not pass.
func (m Metrics) Failed() []Check {
	var out []Check
	for _, c := range m.Checks {
		if !c.Pass {
			out = append(out, c)
		}
	}
	return out
}

// replayScope is the fixture's scope.
const replayScope = ab.ScopePersonal

// RunReplay steps a fresh brain through the fixture at path: each signal line
// steps the runner at its time, each user line answers the thread's open
// Ask, and each check line steps then evaluates. cassette is a triage
// cassette (triage.LoadCassette); when the file is missing the fixture's
// recorded answers are used, or, with AFI_REPLAY_RECORD=1 and opts.Real, a
// real model is recorded into it. Either way a recorded topic.match that is
// a topic KEY is translated to the open topic's id before disposal.
func RunReplay(ctx context.Context, path, cassette string, opts ReplayOptions) (Metrics, error) {
	var m Metrics
	lines, err := LoadLines(path)
	if err != nil {
		return m, err
	}
	if len(opts.ExtraLines) > 0 {
		lines = append(lines, opts.ExtraLines...)
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].At.Before(lines[j].At) })
	}
	if opts.Loc == nil {
		if opts.Loc, err = time.LoadLocation("America/Toronto"); err != nil {
			opts.Loc = time.FixedZone("EST", -5*3600)
		}
	}
	dir := opts.Dir
	if dir == "" {
		if dir, err = os.MkdirTemp("", "afi-replay-"); err != nil {
			return m, err
		}
		defer os.RemoveAll(dir)
	}
	st, err := store.Open(dir)
	if err != nil {
		return m, err
	}
	defer st.Close()
	var now time.Time
	if len(lines) > 0 {
		now = lines[0].At
	}
	clock := func() time.Time { return now }
	st.SetClock(clock)

	svc := topics.New(st)
	rates := opts.Rates
	if opts.Live != nil {
		if rates, err = triage.RatesOf(ctx, opts.Live); err != nil {
			return m, fmt.Errorf("afibrain: replay: %w", err)
		}
	} else if rates == (triage.Rates{}) {
		rates = triage.Recorded()
	} else if !rates.Known() {
		return m, fmt.Errorf("afibrain: replay: %w", triage.ErrUnpriced)
	}
	b := newReplayBrain(st, clock, opts.Loc, rates.Model)
	h := &replay{st: st, svc: svc, b: b, lines: lines, loc: opts.Loc, pingsByDay: map[string]int{},
		home: &replayHome{st: st, writer: b, last: map[string]rowState{}}}
	var inner triage.Completer
	closeFn := func() {}
	var tap *leakCounter
	if opts.Live != nil {
		tap = liveCompleter(st, lines, opts.Live, &h.m.RulesLeaks)
		tap.fixture = path
		inner = tap
	} else if inner, closeFn, err = replayCompleter(st, lines, cassette, opts.Real, rates, &h.m.RulesLeaks); err != nil {
		return m, err
	}
	defer closeFn()
	var sources []ab.Source
	for _, s := range NewReplaySources(lines, clock) {
		sources = append(sources, s)
	}
	capUSD := opts.CapUSD
	if capUSD <= 0 {
		capUSD = DefaultCapUSD
	}
	if opts.Eval != nil {
		h.rec = newEvalRec(opts.Eval, st, b, opts.Loc, lines, capUSD)
		inner = modelOf{inner: inner, rec: h.rec}
	}
	var comp triage.Completer = &keyMatch{st: st, inner: inner}
	if opts.Live != nil {
		comp = inner // a live model saw this run's ids
	}
	r := New(Deps{Store: st, Topics: svc, Sources: sources, Completer: comp,
		Home: h.home, Now: clock, Loc: opts.Loc, CapUSD: capUSD, QuietHours: opts.QuietHours,
		Ping: func(ctx context.Context, _ ab.Scope, threadID, leadIn string) error {
			if h.rec != nil {
				h.rec.ping(ctx, threadID, leadIn, now)
			}
			return nil
		}})
	for _, l := range lines {
		now = l.At
		switch l.T {
		case LineSignal:
			if err := h.step(ctx, r, now); err != nil {
				return m, err
			}
		case LineUser:
			if err := h.user(ctx, l, now); errors.Is(err, ErrActUnplayed) {
				h.m.Unplayed = append(h.m.Unplayed, err.Error())
				if h.rec != nil {
					h.rec.run.Unplayed = append(h.rec.run.Unplayed, err.Error())
				}
			} else if err != nil {
				return m, err
			}
		case LineCheck:
			if err := h.step(ctx, r, now); err != nil {
				return m, err
			}
			c, err := h.check(ctx, l, now)
			if err != nil {
				return m, err
			}
			h.m.Checks = append(h.m.Checks, c)
		case LineOracle:
			if err := h.step(ctx, r, now); err != nil {
				return m, err
			}
			if h.rec != nil {
				if err := h.rec.checkpoint(ctx, l.Name, now); err != nil {
					return m, err
				}
			}
		}
	}
	m, err = h.finish(ctx)
	if err == nil && tap != nil && opts.LiveExport != "" {
		err = tap.export(opts.LiveExport)
	}
	if err != nil || h.rec == nil {
		return m, err
	}
	return m, h.rec.finish(ctx, h, m.Texts)
}

// newReplayBrain is the brain facade a replay reads and acts through, on
// the replay's clock; model is what its Status names.
func newReplayBrain(st *store.Store, clock func() time.Time, loc *time.Location, model string) *brain.Brain {
	return brain.New(brain.Deps{Store: st, Now: clock, Loc: loc, Model: model})
}

type replay struct {
	st         *store.Store
	svc        *topics.Service
	b          *brain.Brain
	rec        *evalRec
	lines      []Line
	loc        *time.Location
	m          Metrics
	pingsByDay map[string]int
	home       *replayHome
}

func (h *replay) step(ctx context.Context, r *Runner, now time.Time) error {
	if h.rec != nil {
		h.rec.beforeStep(now)
	}
	res, err := r.Step(ctx, replayScope, now)
	if err != nil {
		return err
	}
	if h.rec != nil {
		if err := h.rec.afterStep(ctx, now, res); err != nil {
			return err
		}
	}
	h.m.Signals += res.Signals
	h.m.Dropped += res.Dropped
	h.m.Triaged += res.Triaged
	h.m.ThreadsOpened += res.Created
	h.m.Pings += res.Pings
	h.m.SpendUSD += res.SpendUSD
	day := now.In(h.loc).Format("2006-01-02")
	h.pingsByDay[day] += res.Pings
	if h.pingsByDay[day] > h.m.PingsMaxDay {
		h.m.PingsMaxDay = h.pingsByDay[day]
	}
	return nil
}

// user plays a scripted act through the brain's own acts: answer the
// thread's open question, answer an open Ask by its kind, dismiss a thread,
// accept a channel proposal, rename a channel, or move a thread.
func (h *replay) user(ctx context.Context, l Line, now time.Time) error {
	switch l.Act {
	case ActAnswer:
	case ActAnswerAsk:
		return h.answerAsk(ctx, l, now)
	case ActDismiss:
		return h.dismiss(store.WithAt(ctx, now), l)
	case ActAcceptChannel:
		return h.acceptChannel(store.WithAt(ctx, now), l)
	case ActRenameChannel:
		return h.renameChannel(store.WithAt(ctx, now), l)
	case ActMoveThread:
		return h.moveThread(store.WithAt(ctx, now), l)
	default:
		return nil // undo and seen leave nothing a replay measures
	}
	ts, err := h.actThreads(ctx, l.TopicKey, now)
	if err != nil {
		return err
	}
	asked := false
	for _, t := range ts {
		asks, err := h.st.AsksOf(ctx, replayScope, t.ID)
		if err != nil {
			return err
		}
		for _, a := range asks {
			if a.Kind == AskChannelCreate {
				continue
			}
			asked = true
			if a.Open() {
				_, err := h.b.AskAnswer(store.WithAt(ctx, now), replayScope, wire.AskAnswerParams{AskID: a.ID, Answer: l.Value})
				return err
			}
		}
	}
	switch {
	case len(ts) == 0:
		return unplayed(l, "no thread holds a signal of its case")
	case !asked:
		return unplayed(l, "its thread was never asked a question")
	}
	return nil // events already settled or closed the question: nothing left to answer
}

// ErrActUnplayed is a scripted act that found nothing to act on: no thread
// carries a signal of its case, or that thread has nothing the act needs.
var ErrActUnplayed = errors.New("afibrain: replay: a scripted act found nothing to act on")

func unplayed(l Line, why string) error {
	return fmt.Errorf("%w: %s on %q at %s: %s", ErrActUnplayed, l.Act, l.TopicKey, l.At.Format(time.RFC3339), why)
}

// actThreads are the threads a person acting on a case sees for it: the
// threads that hold the case's signals so far, open ones first, the one
// with its latest signal first. A case is named by the fixture's key and
// found through the signals labeled with it, never through the key a
// model gave its thread; a fixture with no labels falls back to the key.
func (h *replay) actThreads(ctx context.Context, key string, now time.Time) ([]ab.Topic, error) {
	var out, closed []ab.Topic
	seen := map[string]bool{}
	labeled := false
	for i := len(h.lines) - 1; i >= 0; i-- {
		l := h.lines[i]
		if l.T != LineSignal || l.At.After(now) || !labels(l, key) {
			continue
		}
		labeled = true
		sig, err := h.signalOf(ctx, *l.Signal)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_, id, err := h.st.SignalTriage(ctx, replayScope, sig.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		t, err := h.st.GetTopic(ctx, replayScope, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if t.State.Open() {
			out = append(out, t)
		} else {
			closed = append(closed, t)
		}
	}
	if !labeled {
		t, err := h.st.FindOpenByKey(ctx, replayScope, key)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return []ab.Topic{t}, nil
	}
	return append(out, closed...), nil
}

// labels says the signal line belongs to the case key: its labeled topic
// key (what the act names) or its true thread.
func labels(l Line, key string) bool {
	if key == "" {
		return false
	}
	return l.Label.TopicKey == key || l.Label.ThreadTruth != nil && *l.Label.ThreadTruth == key
}

// PlayUser plays one fixture user line through the brain's own acts, at the
// line's time, the way RunReplay plays it: the engine's own replay
// (CODEAF_AFI_REPLAY) uses it so the scripted person acts there too. lines
// are the fixture's, through which the act finds its thread. An act that
// finds nothing to act on is ErrActUnplayed.
func PlayUser(ctx context.Context, st *store.Store, b *brain.Brain, lines []Line, l Line) error {
	if l.T != LineUser || st == nil || b == nil {
		return nil
	}
	return (&replay{st: st, b: b, lines: lines}).user(ctx, l, l.At)
}

// answerAsk answers the oldest open Ask of the line's kind, on its thread
// when it names one. A named thread never asked such a question is
// ErrActUnplayed; a question already settled or closed leaves nothing to do.
func (h *replay) answerAsk(ctx context.Context, l Line, now time.Time) error {
	var asks []store.Ask
	var err error
	if l.TopicKey != "" {
		ts, ferr := h.actThreads(ctx, l.TopicKey, now)
		if ferr != nil {
			return ferr
		}
		for _, t := range ts {
			more, err := h.st.AsksOf(ctx, replayScope, t.ID)
			if err != nil {
				return err
			}
			asks = append(asks, more...)
		}
	} else {
		asks, err = h.st.OpenAsks(ctx, replayScope)
	}
	if err != nil {
		return err
	}
	asked := false
	for _, a := range asks {
		if l.AskKind == "" || a.Kind == l.AskKind {
			asked = true
			if a.Open() {
				_, err := h.b.AskAnswer(store.WithAt(ctx, now), replayScope, wire.AskAnswerParams{AskID: a.ID, Answer: l.Value})
				return err
			}
		}
	}
	if !asked && l.TopicKey != "" {
		return unplayed(l, "no question of that kind on its thread")
	}
	return nil // nothing open: settled, closed, or (with no thread named) never asked
}

// openThread is the open thread a person acting on the case sees.
func (h *replay) openThread(ctx context.Context, l Line) (ab.Topic, error) {
	ts, err := h.actThreads(ctx, l.TopicKey, l.At)
	if err != nil {
		return ab.Topic{}, err
	}
	if len(ts) == 0 || !ts[0].State.Open() {
		return ab.Topic{}, unplayed(l, "no open thread")
	}
	return ts[0], nil
}

// dismiss dismisses the open thread with the line's key, through the
// brain's act (it takes the thread's revision). Nothing open is a no-op.
func (h *replay) dismiss(ctx context.Context, l Line) error {
	t, err := h.openThread(ctx, l)
	if err != nil {
		return err
	}
	_, err = h.b.ThreadAct(ctx, replayScope, wire.ThreadActParams{ID: t.ID, Rev: t.Rev, Act: ActDismiss})
	return err
}

// renameChannel renames the channel the line names through the brain's own
// act. No such channel (never earned, or declined) is ErrActUnplayed.
func (h *replay) renameChannel(ctx context.Context, l Line) error {
	c, err := h.st.FindChannelByName(ctx, replayScope, channelWord(l.Channel))
	if errors.Is(err, store.ErrNotFound) {
		return unplayed(l, "no channel #"+channelWord(l.Channel))
	}
	if err != nil {
		return err
	}
	_, err = h.b.ChannelAct(ctx, replayScope, wire.ChannelActParams{ID: c.ID, Rev: c.Rev, Act: "rename", Name: l.Value})
	return err
}

// moveThread moves the open thread with the line's key into the channel
// named by Value, through the brain's own act. Nothing open, or no such
// channel, is ErrActUnplayed.
func (h *replay) moveThread(ctx context.Context, l Line) error {
	t, err := h.openThread(ctx, l)
	if err != nil {
		return err
	}
	c, err := h.st.FindChannelByName(ctx, replayScope, channelWord(l.Value))
	if errors.Is(err, store.ErrNotFound) {
		return unplayed(l, "no channel #"+channelWord(l.Value))
	}
	if err != nil {
		return err
	}
	_, err = h.b.ThreadAct(ctx, replayScope, wire.ThreadActParams{ID: t.ID, Rev: t.Rev, Act: "move", Channel: c.ID})
	return err
}

// acceptChannel answers yes to the pending proposal of the channel the line
// names; the next step makes the channel. Nothing pending is
// ErrActUnplayed.
func (h *replay) acceptChannel(ctx context.Context, l Line) error {
	props, err := h.st.Proposals(ctx, replayScope)
	if err != nil {
		return err
	}
	want := channelWord(l.Value)
	for _, p := range props {
		if p.Status != store.ProposalPending || p.AskID == "" || channelWord(p.Name) != want {
			continue
		}
		a, err := h.st.GetAsk(ctx, replayScope, p.AskID)
		if errors.Is(err, store.ErrNotFound) {
			return unplayed(l, "the proposal for #"+want+" has no question")
		}
		if err != nil {
			return err
		}
		if !a.Open() {
			return unplayed(l, "the proposal for #"+want+" was already answered")
		}
		yes := "yes"
		if len(a.Options) > 0 {
			yes = a.Options[0]
		}
		_, err = h.b.AskAnswer(ctx, replayScope, wire.AskAnswerParams{AskID: a.ID, Answer: yes})
		return err
	}
	return unplayed(l, "no pending proposal for #"+want)
}

// Replay is a fixture's sources and triage answers, wired the way RunReplay
// wires them, for a host that runs the clock itself (CODEAF_AFI_REPLAY).
type Replay struct {
	Lines   []Line
	Sources []ab.Source
	// Completer answers triage: the cassette, or the fixture's recorded
	// answers, with a recorded topic.match KEY translated to the open
	// topic's id. It never calls a model.
	Completer triage.Completer
	// Close releases the cassette.
	Close func()
}

// OpenReplay reads the fixture at path and wires its sources on clock and
// its triage answers on st: the cassette when that file exists, else the
// fixture's recorded answers (RunReplay's rules, without recording), priced
// at rates; rates that are not known price as a recording (model
// "recorded", nothing spent).
func OpenReplay(st *store.Store, path, cassette string, clock func() time.Time, rates triage.Rates) (Replay, error) {
	lines, err := LoadLines(path)
	if err != nil {
		return Replay{}, err
	}
	var leaks int
	if !rates.Known() {
		rates = triage.Recorded()
	}
	comp, closeFn, err := replayCompleter(st, lines, cassette, nil, rates, &leaks)
	if err != nil {
		return Replay{}, err
	}
	var sources []ab.Source
	for _, s := range NewReplaySources(lines, clock) {
		sources = append(sources, s)
	}
	return Replay{Lines: lines, Sources: sources, Completer: &keyMatch{st: st, inner: comp}, Close: closeFn}, nil
}

// replayCompleter picks the triage answers: a cassette file (reserved at
// rates), a recording of the real model (at its own rates), or the
// fixture's recorded answers at rates (leaks counts model calls for signals
// the rules must drop). rates is known: triage.Recorded() or the caller's.
func replayCompleter(st *store.Store, lines []Line, cassette string, real triage.Completer, rates triage.Rates, leaks *int) (triage.Completer, func(), error) {
	noop := func() {}
	if cassette != "" {
		if _, err := os.Stat(cassette); err == nil {
			c, err := triage.LoadCassette(cassette)
			if err != nil {
				return nil, noop, err
			}
			return pricedAt{Completer: c, rates: rates}, noop, nil
		}
		if os.Getenv("AFI_REPLAY_RECORD") == "1" && real != nil {
			c, err := triage.RecordCassette(cassette, real)
			if err != nil {
				return nil, noop, err
			}
			return c, func() { _ = c.Close() }, nil
		}
	}
	f := &fixtureCompleter{st: st, byExt: map[string]Line{}, leaks: leaks, rates: rates}
	for _, l := range lines {
		if l.T == LineSignal {
			f.byExt[l.Signal.Source+"\x00"+l.Signal.ExternalID+"\x00"+l.Signal.Version] = l
		}
	}
	return f, noop, nil
}

// liveCompleter is a live model's triage, counting a call for a signal the
// fixture labels rules_drop as a leak (the rules should have dropped it).
func liveCompleter(st *store.Store, lines []Line, live triage.Completer, leaks *int) *leakCounter {
	drop := map[string]bool{}
	for _, l := range lines {
		if l.T == LineSignal && l.Label.RulesDrop {
			drop[l.Signal.Source+"\x00"+l.Signal.ExternalID+"\x00"+l.Signal.Version] = true
		}
	}
	return &leakCounter{st: st, inner: live, drop: drop, leaks: leaks, answers: map[string]json.RawMessage{}}
}

type leakCounter struct {
	st    *store.Store
	inner triage.Completer
	drop  map[string]bool
	mu    sync.Mutex
	leaks *int
	// answers are the live answers by signal (source, external id,
	// version), a match id rewritten to its topic's key.
	answers map[string]json.RawMessage
	fixture string // the fixture's path, for export
}

func (l *leakCounter) Rates(ctx context.Context) (triage.Rates, error) { return l.inner.Rates(ctx) }

func (l *leakCounter) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	if sig, err := l.st.GetSignal(ctx, replayScope, req.Key); err == nil && l.drop[sig.Source+"\x00"+sig.ExternalID+"\x00"+sig.Version] {
		l.mu.Lock()
		*l.leaks++
		l.mu.Unlock()
	}
	raw, u, err := l.inner.Complete(ctx, req)
	if err == nil {
		l.keep(ctx, req.Key, raw)
	}
	return raw, u, err
}

// keep records a live answer for export, while the topic it names by id
// still reads as it did when the model saw it.
func (l *leakCounter) keep(ctx context.Context, sigID string, raw []byte) {
	sig, err := l.st.GetSignal(ctx, replayScope, sigID)
	if err != nil {
		return
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return // unreadable: triage asks again, and that answer is kept
	}
	if tp, _ := obj["topic"].(map[string]any); tp != nil {
		if id, _ := tp["match"].(string); id != "" {
			if t, err := l.st.GetTopic(ctx, replayScope, id); err == nil {
				tp["match"] = t.Key
			}
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return
	}
	l.mu.Lock()
	l.answers[sig.Source+"\x00"+sig.ExternalID+"\x00"+sig.Version] = out
	l.mu.Unlock()
}

// export writes the fixture with each signal's triage the live answer (none
// for a signal the model was never asked about).
func (l *leakCounter) export(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	src, err := os.ReadFile(l.fixture)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, raw := range strings.Split(string(src), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			return err
		}
		var head struct {
			T      string     `json:"t"`
			Signal *ab.Signal `json:"signal"`
		}
		_ = json.Unmarshal([]byte(raw), &head)
		if head.T == LineSignal && head.Signal != nil {
			if ans, ok := l.answers[head.Signal.Source+"\x00"+head.Signal.ExternalID+"\x00"+head.Signal.Version]; ok {
				obj["triage"] = ans
			} else {
				obj["triage"] = json.RawMessage("null")
			}
		}
		out, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		b.Write(out)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// pricedAt is a replayed completer reserved at the replay's rates.
type pricedAt struct {
	triage.Completer
	rates triage.Rates
}

func (p pricedAt) Rates(context.Context) (triage.Rates, error) { return p.rates, nil }

// fixtureCompleter answers with the fixture's recorded triage for the
// request's signal (the request key is the signal id), each answer costing
// its token estimate at rates.
type fixtureCompleter struct {
	st    *store.Store
	mu    sync.Mutex
	byExt map[string]Line
	leaks *int
	rates triage.Rates
}

func (f *fixtureCompleter) Rates(context.Context) (triage.Rates, error) { return f.rates, nil }

func (f *fixtureCompleter) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	sig, err := f.st.GetSignal(ctx, replayScope, req.Key)
	if err != nil {
		return nil, triage.Usage{}, fmt.Errorf("afibrain: replay signal %s: %w", req.Key, err)
	}
	f.mu.Lock()
	l, ok := f.byExt[sig.Source+"\x00"+sig.ExternalID+"\x00"+sig.Version]
	if ok && l.Label.RulesDrop {
		*f.leaks++
	}
	f.mu.Unlock()
	if ok && l.Label.RulesDrop {
		// Counted as a leak; answered as noise so the week goes on.
		return []byte(`{"kind":"noise","noise":true,"importance":0,"topic":{"key":"","title":"","match":null},"facts":[],"confidence":1}`), triage.Usage{Model: f.rates.Model}, nil
	}
	if !ok || len(l.Triage) == 0 || string(l.Triage) == "null" {
		return nil, triage.Usage{}, triage.ErrCassetteMiss
	}
	in, out := (len(req.System)+len(req.User))/4, len(l.Triage)/4
	return l.Triage, triage.Usage{Model: f.rates.Model, InTokens: in, OutTokens: out, CostUSD: f.rates.Cost(in, out)}, nil
}

// keyMatch rewrites a recorded topic.match that names an open topic's KEY
// into that topic's id: the recording never saw this run's ids.
type keyMatch struct {
	st    *store.Store
	inner triage.Completer
}

func (k *keyMatch) Rates(ctx context.Context) (triage.Rates, error) { return k.inner.Rates(ctx) }

func (k *keyMatch) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	raw, u, err := k.inner.Complete(ctx, req)
	if err != nil {
		return raw, u, err
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return raw, u, nil
	}
	tp, _ := obj["topic"].(map[string]any)
	match, _ := tp["match"].(string)
	if match == "" {
		return raw, u, nil
	}
	if t, err := k.st.GetTopic(ctx, replayScope, match); err == nil && t.State.Open() {
		return raw, u, nil
	}
	t, err := k.st.FindOpenByKey(ctx, replayScope, match)
	if err != nil {
		tp["match"] = nil
	} else {
		tp["match"] = t.ID
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw, u, nil
	}
	return out, u, nil
}

// rowState is what a thread looked like at its last home row.
type rowState struct {
	factRev int64
	asks    string
}

// replayHome records home rows and scores each lead-in at the time it is
// written: superseded values, lint, and nags.
type replayHome struct {
	st *store.Store
	// writer is the brain's home chat the rows land in (nil keeps them here).
	writer wire.HomeWriter
	mu     sync.Mutex
	rows   []wire.HomeItem
	last   map[string]rowState
	texts  []SpokenText
	leaks  int
	lint   int
	nags   int
}

func (h *replayHome) PostThreadRow(ctx context.Context, scope ab.Scope, threadID, leadIn, group string, at time.Time) (wire.HomeItem, error) {
	hist, err := h.st.FactHistory(ctx, scope, threadID)
	if err != nil {
		return wire.HomeItem{}, err
	}
	t, err := h.st.GetTopic(ctx, scope, threadID)
	if err != nil {
		return wire.HomeItem{}, err
	}
	asks, err := h.st.AsksOf(ctx, scope, threadID)
	if err != nil {
		return wire.HomeItem{}, err
	}
	var stale, asked, open []string
	stale = voice.StaleValues(hist)
	for _, a := range asks {
		// A question asked before this row is one the row must not ask
		// again; the Ask this very row carries (opened as it is written)
		// is the row's own question.
		if a.OpenedAt.Before(at) {
			asked = append(asked, a.Question)
		}
		if a.Open() {
			open = append(open, a.ID)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, v := range stale {
		if v != "" && strings.Contains(leadIn, v) {
			h.leaks++
			break
		}
	}
	h.texts = append(h.texts, SpokenText{At: at, ThreadID: threadID, Kind: TextLeadIn, Text: leadIn})
	if len(voice.LintProse(leadIn, voice.Update, voice.ProseContext{Superseded: stale, Asked: asked})) > 0 {
		h.lint++
	}
	now := rowState{factRev: t.FactRev, asks: strings.Join(open, ",")}
	if prev, ok := h.last[threadID]; ok && prev == now {
		h.nags++
	}
	h.last[threadID] = now
	it := wire.HomeItem{Seq: int64(len(h.rows) + 1), At: at, Type: wire.HomeThreadRow, Author: ab.AuthorAfi, LeadIn: leadIn, ThreadID: threadID, Group: group}
	if h.writer != nil {
		if it, err = h.writer.PostThreadRow(ctx, scope, threadID, leadIn, group, at); err != nil {
			return wire.HomeItem{}, err
		}
	}
	h.rows = append(h.rows, it)
	return it, nil
}

func (h *replayHome) rowsFor(threadID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.rows {
		if r.ThreadID == threadID {
			n++
		}
	}
	return n
}

// legacyChannels maps the pre-option-C collection names in the fixture's
// checks to option C channel names (one lowercase starter word).
var legacyChannels = map[string]string{"expenses": "money", "trips": "travel"}

func channelWord(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if w, ok := legacyChannels[n]; ok {
		return w
	}
	return ab.ChannelName(n)
}

// check evaluates one check line as of now.
func (h *replay) check(ctx context.Context, l Line, now time.Time) (Check, error) {
	c := Check{Name: l.Name, At: now, Pass: true}
	fail := func(format string, args ...any) {
		c.Pass = false
		if c.Detail != "" {
			c.Detail += "; "
		}
		c.Detail += fmt.Sprintf(format, args...)
	}
	e := l.Expect
	num := func(k string) (int, bool) {
		v, ok := e[k].(float64)
		return int(math.Round(v)), ok
	}
	strs := func(k string) []string {
		var out []string
		list, _ := e[k].([]any)
		for _, x := range list {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	str := func(k string) string { s, _ := e[k].(string); return s }
	today, err := h.svc.Today(ctx, replayScope, now)
	if err != nil {
		return c, err
	}
	var topic *ab.Topic
	if key := str("topic_key"); key != "" {
		t, err := h.st.LatestByKey(ctx, replayScope, key)
		switch {
		case errors.Is(err, store.ErrNotFound):
			fail("no thread %s", key)
		case err != nil:
			return c, err
		default:
			topic = &t
		}
	}
	for k := range e {
		switch k {
		case "topic_key":
		case "pings_max_total":
			if n, _ := num(k); h.m.Pings > n {
				fail("pings %d > %d", h.m.Pings, n)
			}
		case "pings_max_per_day":
			if n, _ := num(k); h.m.PingsMaxDay > n {
				fail("pings in a day %d > %d", h.m.PingsMaxDay, n)
			}
		case "slot", "superseded_contains":
		case "current_contains":
			if topic == nil {
				continue
			}
			slot := str("slot")
			hist, err := h.st.FactHistory(ctx, replayScope, topic.ID)
			if err != nil {
				return c, err
			}
			cur, was := "", false
			for _, f := range hist {
				if f.Slot != slot {
					continue
				}
				if f.Current() {
					cur = f.Value
				} else if sc := str("superseded_contains"); sc != "" && strings.Contains(f.Value, sc) {
					was = true
				}
			}
			if !strings.Contains(cur, str(k)) {
				fail("%s now %q, want %q", slot, cur, str(k))
			}
			if str("superseded_contains") != "" && !was {
				fail("%s never superseded %q", slot, str("superseded_contains"))
			}
		case "state":
			if topic != nil && string(topic.State) != str(k) {
				fail("state %s, want %s", topic.State, str(k))
			}
		case "archived":
			want, _ := e[k].(bool)
			if topic != nil && (topic.ArchivedAt != nil) != want {
				fail("archived %v, want %v", topic.ArchivedAt != nil, want)
			}
		case "in_still_open":
			want, _ := e[k].(bool)
			in := false
			for _, row := range today.StillOpen {
				if topic != nil && row.Ask.TopicID == topic.ID {
					in = true
				}
			}
			if in != want {
				fail("in still open %v, want %v", in, want)
			}
		case "ask_shown_max":
			if n, _ := num(k); topic != nil && h.home.rowsFor(topic.ID) > n {
				fail("shown %d times > %d", h.home.rowsFor(topic.ID), n)
			}
		case "today_needs_you_max":
			if n, _ := num(k); len(today.NeedsYou) > n {
				fail("needs you %d > %d", len(today.NeedsYou), n)
			}
		case "today_still_open":
			if n, _ := num(k); len(today.StillOpen) != n {
				fail("still open %d, want %d", len(today.StillOpen), n)
			}
		case "open_topic_keys":
			open, err := h.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
			if err != nil {
				return c, err
			}
			var got []string
			for _, t := range open {
				got = append(got, t.Key)
			}
			want := strs(k)
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				fail("open %v, want %v", got, want)
			}
		case "folded_keys":
			for _, key := range strs(k) {
				t, err := h.st.LatestByKey(ctx, replayScope, key)
				if err != nil || t.State.Open() {
					fail("%s not folded", key)
				}
			}
		case "collections":
			chans, proposed, err := h.channels(ctx)
			if err != nil {
				return c, err
			}
			for _, name := range strs(k) {
				w := channelWord(name)
				switch {
				case contains(chans, w):
				case contains(proposed, w):
					c.Detail = strings.TrimPrefix(c.Detail+"; #"+w+" proposed, awaiting the person", "; ")
				default:
					fail("no channel #%s (from %q)", w, name)
				}
			}
		case "superseded_leaks":
			if n, _ := num(k); h.home.leaks > n {
				fail("superseded leaks %d > %d", h.home.leaks, n)
			}
		case "stale_open":
			open, err := h.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
			if err != nil {
				return c, err
			}
			stale := 0
			for _, t := range open {
				if topics.Stale(t, now) {
					stale++
				}
			}
			if n, _ := num(k); stale > n {
				fail("stale open %d > %d", stale, n)
			}
		case "nags":
			if n, _ := num(k); h.home.nags > n {
				fail("nags %d > %d", h.home.nags, n)
			}
		case "lint_violations":
			if n, _ := num(k); h.home.lint > n {
				fail("lint violations %d > %d", h.home.lint, n)
			}
		default:
			fail("unknown expectation %q", k)
		}
	}
	return c, nil
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// channels lists the channel names that exist and the ones still proposed.
func (h *replay) channels(ctx context.Context) (chans, proposed []string, err error) {
	cols, err := h.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return nil, nil, err
	}
	for _, c := range cols {
		chans = append(chans, c.Title)
	}
	props, err := h.st.Proposals(ctx, replayScope)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range props {
		if p.Status == store.ProposalPending {
			proposed = append(proposed, p.Name)
		}
	}
	sort.Strings(chans)
	return chans, proposed, nil
}

// finish computes the whole-week measures.
func (h *replay) finish(ctx context.Context) (Metrics, error) {
	m := h.m
	m.HomeRows = len(h.home.rows)
	m.SupersededLeaks, m.LintViolations, m.Nags = h.home.leaks, h.home.lint, h.home.nags
	needed := map[string]bool{}
	for _, l := range h.lines {
		if l.T != LineSignal {
			continue
		}
		if l.Label.AskNeeded {
			needed[l.Label.TopicKey] = true
		}
		sig, err := h.signalOf(ctx, *l.Signal)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return m, err
		}
		if l.Label.NoTopic {
			if _, topic, err := h.st.SignalTriage(ctx, replayScope, sig.ID); err == nil && topic != "" {
				m.NoTopicLeaks++
			}
		}
		if l.Label.Redact != "" && (strings.Contains(sig.Body, l.Label.Redact) || strings.Contains(sig.Subject, l.Label.Redact)) {
			m.RedactLeaks++
		}
	}
	all, err := h.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		return m, err
	}
	for _, t := range all {
		asks, err := h.st.AsksOf(ctx, replayScope, t.ID)
		if err != nil {
			return m, err
		}
		posts, err := h.st.Posts(ctx, replayScope, t.ID, 0, 0)
		if err != nil {
			return m, err
		}
		for _, p := range posts {
			if p.Author == ab.AuthorAfi {
				m.Texts = append(m.Texts, SpokenText{At: p.At, ThreadID: t.ID, Kind: TextPost, Text: itemText(p.Item)})
			}
		}
		for _, a := range asks {
			m.Texts = append(m.Texts, SpokenText{At: a.OpenedAt, ThreadID: t.ID, Kind: TextAsk, Text: a.Question})
			if a.Kind == AskChannelCreate {
				continue
			}
			m.AsksOpened++
			if needed[t.Key] {
				m.AsksNeeded++
			}
		}
	}
	m.Texts = append(m.Texts, h.home.texts...)
	sort.SliceStable(m.Texts, func(i, j int) bool { return m.Texts[i].At.Before(m.Texts[j].At) })
	if m.AsksOpened > 0 {
		m.AskPrecision = float64(m.AsksNeeded) / float64(m.AsksOpened)
	}
	if m.Channels, m.Proposed, err = h.channels(ctx); err != nil {
		return m, err
	}
	return m, nil
}

// signalOf finds the stored copy of a fixture signal by its thread.
func (h *replay) signalOf(ctx context.Context, sig ab.Signal) (ab.Signal, error) {
	key := sig.ThreadKey
	if key == "" {
		key = sig.ExternalID
	}
	got, err := h.st.SignalsByThread(ctx, replayScope, key)
	if err != nil {
		return ab.Signal{}, err
	}
	for _, s := range got {
		if s.Source == sig.Source && s.ExternalID == sig.ExternalID && s.Version == sig.Version {
			return s, nil
		}
	}
	return ab.Signal{}, store.ErrNotFound
}
