package brain

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Deps are what the facade reads and calls. Store is required; a nil Topics
// is made over Store, so the host's AfiDeps fill it field for field
// (Store, Completer, Agents, Now, Loc, Model). Any other may be nil and the calls that need it degrade: Status without a
// Meter reports zeros, the agent channel calls return ErrNoAgents, and a
// reply without a Completer says Afi can't answer right now.
type Deps struct {
	Store     *store.Store
	Topics    *topics.Service
	Agents    wire.AgentJobs
	Meter     wire.Meter
	Completer wire.Completer
	// Now is the clock (the replay harness runs a virtual one); nil is the
	// store's clock.
	Now func() time.Time
	// Loc labels deadlines ("by 4:20 pm"); nil is the local zone.
	Loc *time.Location
	// Model is the model name Status reports.
	Model string
	// Replay: Now is a replay's virtual clock, which Status reports as
	// ReplayAt.
	Replay bool
}

// Brain implements wire.Brain and wire.HomeWriter.
type Brain struct {
	st     *store.Store
	topics *topics.Service
	// mu guards agents and meter, which the host may bind after New.
	mu     sync.RWMutex
	agents wire.AgentJobs
	meter  wire.Meter
	comp   wire.Completer
	now    func() time.Time
	loc    *time.Location
	model  string
	replay bool
}

var (
	_ wire.Brain      = (*Brain)(nil)
	_ wire.HomeWriter = (*Brain)(nil)
)

// ErrNoAgents is returned by the agent channel calls when no AgentJobs is set.
var ErrNoAgents = errors.New("afibrain: agent channels aren't available here")

// New makes the facade.
func New(d Deps) *Brain {
	b := &Brain{st: d.Store, topics: d.Topics, agents: d.Agents, meter: d.Meter, comp: d.Completer,
		now: d.Now, loc: d.Loc, model: d.Model, replay: d.Replay}
	if b.topics == nil {
		b.topics = topics.New(d.Store)
	}
	if b.now == nil {
		b.now = d.Store.Now
	}
	if b.loc == nil {
		b.loc = time.Local
	}
	return b
}

// SetMeter binds the Meter after New (the host builds the brain before the
// runner that supplies it). Safe while other calls run.
func (b *Brain) SetMeter(m wire.Meter) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.meter = m
}

// SetAgents binds the AgentJobs after New. Safe while other calls run.
func (b *Brain) SetAgents(a wire.AgentJobs) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.agents = a
}

func (b *Brain) agentJobs() wire.AgentJobs {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.agents
}

func (b *Brain) meterOf() wire.Meter {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.meter
}

func checkScope(scope ab.Scope) error {
	if !scope.Valid() {
		return ab.ErrScopeWall
	}
	return nil
}

// Working is the one rule for "Afi is working on it": the thread is open and
// Afi owns its next step. The dot pulses and the desk groups it as running.
func Working(t ab.Topic) bool {
	return t.State.Open() && strings.EqualFold(strings.TrimSpace(t.Next.Owner), ab.OwnerAfi)
}

// rowKit holds what every row in one call shares: the clock, the channel
// names, each thread's oldest open Ask and the post counts.
type rowKit struct {
	now    time.Time
	loc    *time.Location
	names  map[string]string
	asks   map[string]store.Ask
	counts map[string]int
}

func (b *Brain) kit(ctx context.Context, scope ab.Scope) (*rowKit, error) {
	k := &rowKit{now: b.now(), loc: b.loc, names: map[string]string{}, asks: map[string]store.Ask{}}
	chans, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	for _, c := range chans {
		k.names[c.ID] = c.Title
	}
	asks, err := b.st.OpenAsks(ctx, scope)
	if err != nil {
		return nil, err
	}
	for _, a := range asks { // oldest first: keep the first per thread
		if _, ok := k.asks[a.TopicID]; !ok {
			k.asks[a.TopicID] = a
		}
	}
	if k.counts, err = b.st.PostCounts(ctx, scope); err != nil {
		return nil, err
	}
	return k, nil
}

// homeDot is the thread's dot as package home sees it (working included),
// with the open Ask's age so a stuck thread turns red.
func (k *rowKit) homeDot(t ab.Topic) (string, string) {
	var opened *time.Time
	if a, ok := k.asks[t.ID]; ok {
		at := a.OpenedAt
		opened = &at
	}
	return home.DotWithAsk(t, Working(t), opened, k.now)
}

func (k *rowKit) row(t ab.Topic) wire.ThreadRow {
	w := Working(t)
	dot, word := k.homeDot(t)
	if dot == home.DotWorking { // the wire has four colours; working pulses
		dot = wire.DotBlue
	}
	var question []ab.Segment
	if a, ok := k.asks[t.ID]; ok {
		question = home.Segments(a.Question)
	}
	r := wire.ThreadRow{ID: t.ID, Rev: t.Rev, Title: t.Title, Kind: t.Kind, State: string(t.State), Dot: dot,
		Working: w, DeskGroup: home.DeskGroup(t, w), DotWord: word, Fact: home.FactWithAsk(t, question),
		Replies: k.counts[t.ID], ChangedAt: t.UpdatedAt, Unread: t.Unread()}
	if r.Fact == nil {
		r.Fact = []ab.Segment{}
	}
	if t.Channel != "" {
		r.Channel = &wire.Ref{ID: t.Channel, Name: k.names[t.Channel]}
	}
	if d := home.DeadlineLabel(t, k.now, k.loc); d != nil {
		r.Deadline = &wire.Deadline{At: d.At, Label: d.Label}
	}
	return r
}

func (k *rowKit) rows(ts []ab.Topic) []wire.ThreadRow {
	out := make([]wire.ThreadRow, 0, len(ts))
	for _, t := range ts {
		out = append(out, k.row(t))
	}
	sortRows(out)
	return out
}

var groupRank = map[string]int{wire.GroupNeedsYou: 0, wire.GroupRunning: 1, wire.GroupWaiting: 2, wire.GroupDone: 3}

// sortRows orders rows for the desk: needs you (red first, then by
// deadline, undated last), running, waiting, done; newest change first
// inside the other groups.
func sortRows(rows []wire.ThreadRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ga, gb := groupRank[a.DeskGroup], groupRank[b.DeskGroup]; ga != gb {
			return ga < gb
		}
		if a.DeskGroup == wire.GroupNeedsYou {
			if (a.Dot == wire.DotRed) != (b.Dot == wire.DotRed) {
				return a.Dot == wire.DotRed
			}
			if a.Deadline != nil && b.Deadline != nil && !a.Deadline.At.Equal(b.Deadline.At) {
				return a.Deadline.At.Before(b.Deadline.At)
			}
			if (a.Deadline == nil) != (b.Deadline == nil) {
				return a.Deadline != nil
			}
		}
		return a.ChangedAt.After(b.ChangedAt)
	})
}

// thread reads a case Topic in scope; a channel reads as ErrNotFound.
func (b *Brain) thread(ctx context.Context, scope ab.Scope, id string) (ab.Topic, error) {
	if err := checkScope(scope); err != nil {
		return ab.Topic{}, err
	}
	t, err := b.st.GetTopic(ctx, scope, id)
	if err != nil {
		return ab.Topic{}, err
	}
	if t.Class != ab.ClassCase {
		return ab.Topic{}, store.ErrNotFound
	}
	return t, nil
}

// threadRow reads one thread's row.
func (b *Brain) threadRow(ctx context.Context, scope ab.Scope, id string) (wire.ThreadRow, error) {
	t, err := b.thread(ctx, scope, id)
	if err != nil {
		return wire.ThreadRow{}, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return wire.ThreadRow{}, err
	}
	return k.row(t), nil
}

// supersededValues are the values a thread no longer holds: every value in
// its history that is not a current value (A → B → A keeps A speakable).
func supersededValues(history []ab.Fact) []string {
	cur := map[string]bool{}
	for _, f := range history {
		if f.Current() {
			cur[f.Value] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, f := range history {
		if !f.Current() && !cur[f.Value] && !seen[f.Value] && strings.TrimSpace(f.Value) != "" {
			seen[f.Value] = true
			out = append(out, f.Value)
		}
	}
	return out
}
