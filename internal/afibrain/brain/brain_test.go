package brain_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var (
	ctx      = context.Background()
	personal = ab.ScopePersonal
	acme     = ab.OrgScope("acme")
)

// fakeCompleter answers from a script and records every request.
type fakeCompleter struct {
	replies []string
	reqs    []wire.TextRequest
	err     error
}

func (f *fakeCompleter) Text(_ context.Context, req wire.TextRequest) (string, float64, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return "", 0, f.err
	}
	if len(f.replies) == 0 {
		return "Done.", 0.001, nil
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, 0.001, nil
}

// fakeAgents makes agent channels as plain collections.
type fakeAgents struct {
	st       *store.Store
	drafted  []string
	change   string
	approved []string
}

func (f *fakeAgents) Draft(_ context.Context, _ ab.Scope, sentence string) (wire.Draft, error) {
	f.drafted = append(f.drafted, sentence)
	return wire.Draft{AgentJob: ab.AgentJob{Sentence: sentence, Job: ab.JobPost, Summary: "AI news, 5 items", BudgetUSD: 5}, Name: "ainews", QuoteUSD: 0.002}, nil
}

func (f *fakeAgents) Create(c context.Context, scope ab.Scope, d wire.Draft) (string, string, error) {
	job := d.AgentJob
	job.AutomationID = "auto_1"
	ch, err := f.st.CreateTopic(c, ab.Topic{Scope: scope, Kind: ab.KindGeneric, Key: "agent:" + d.Name, Title: d.Name,
		Class: ab.ClassCollection, Origin: ab.OriginAgent, Rule: &ab.CollectRule{Agent: &job}})
	if err != nil {
		return "", "", err
	}
	return ch.ID, "auto_1", nil
}

func (f *fakeAgents) Steer(context.Context, ab.Scope, string, string) (string, error) {
	if f.change != "" {
		return f.change, nil
	}
	return "Now also covers robotics.", nil
}

func (f *fakeAgents) Approve(_ context.Context, _ ab.Scope, _, pendingID string, approve bool) (string, error) {
	f.approved = append(f.approved, pendingID)
	if !approve {
		return "", nil
	}
	return "I've updated #ainews: its budget is $5 a month.", nil
}

func (f *fakeAgents) Header(context.Context, ab.Scope, string) (*wire.AgentHeader, error) {
	return &wire.AgentHeader{Job: ab.JobPost, Summary: "AI news, 5 items", Trust: "asks_first", BudgetUSD: 5}, nil
}

type fakeMeter struct{}

func (fakeMeter) SpentToday(context.Context, ab.Scope, time.Time) (float64, error) { return 0.42, nil }
func (fakeMeter) CapUSD() float64                                                  { return 2 }
func (fakeMeter) PingsToday(context.Context, ab.Scope, time.Time) (int, error)     { return 3, nil }
func (fakeMeter) LastBackfill(context.Context, ab.Scope) (*wire.Backfill, error) {
	return &wire.Backfill{Source: ab.SourceGmail, DaysCovered: 30, Done: true}, nil
}

// world is a small synthetic Dot week: a Boston trip whose return flight was
// superseded and that needs you soon, an offer waiting on the vendor, an
// expense Afi is filing, and a loose reminder with no channel.
type world struct {
	st     *store.Store
	svc    *topics.Service
	b      *brain.Brain
	now    *time.Time
	comp   *fakeCompleter
	agents *fakeAgents

	travel, money, news      ab.Topic
	trip, offer, work, loose ab.Topic
}

func (w *world) tick(d time.Duration) { *w.now = w.now.Add(d) }

func (w *world) deps() brain.Deps {
	return brain.Deps{Store: w.st, Topics: w.svc, Agents: w.agents, Meter: fakeMeter{}, Completer: w.comp,
		Now: func() time.Time { return *w.now }, Loc: time.UTC, Model: "flash"}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	w := &world{st: st, svc: topics.New(st), now: &now, comp: &fakeCompleter{}, agents: &fakeAgents{st: st}}
	st.SetClock(func() time.Time { return *w.now })
	w.travel = w.channel(t, "travel", ab.OriginAuto)
	w.money = w.channel(t, "money", ab.OriginAuto)
	w.news = w.channel(t, "news", ab.OriginAgent)
	w.apply(t, topics.Update{Key: "booking:QX7", Kind: ab.KindTravel, Title: "Boston trip", Channel: "travel",
		Facts: []store.FactInput{{Slot: "status", Value: "cancelled"}, {Slot: "return", Value: "AC342"}}})
	w.tick(time.Minute)
	due := w.now.Add(time.Hour)
	w.trip = w.apply(t, topics.Update{Key: "booking:QX7", Kind: ab.KindTravel,
		Facts:    []store.FactInput{{Slot: "return", Value: "UA902"}},
		NeedsYou: true, Question: "Rebook on the new return?", Recommended: "Yes", ActionType: "rebook", Deadline: &due})
	w.offer = w.apply(t, topics.Update{Key: "offer:eleven", Kind: ab.KindMoneyOffer, Title: "Lumora offer", Channel: "money",
		Facts: []store.FactInput{{Slot: "offer", Value: "annual plan"}}, Next: ab.Next{Step: "their reply", Owner: "@sales"}})
	w.work = w.apply(t, topics.Update{Key: "expense:uber", Kind: ab.KindExpense, Title: "Uber expense",
		Facts: []store.FactInput{{Slot: "merchant", Value: "Uber"}}, Next: ab.Next{Step: "filing the receipt", Owner: ab.OwnerAfi}})
	w.loose = w.apply(t, topics.Update{Key: "gen:dentist", Kind: ab.KindGeneric, Title: "Dentist reminder",
		Facts: []store.FactInput{{Slot: "status", Value: "booked"}}})
	w.b = brain.New(w.deps())
	return w
}

func (w *world) channel(t *testing.T, name, origin string) ab.Topic {
	t.Helper()
	c, err := w.st.CreateTopic(ctx, ab.Topic{Scope: personal, Kind: ab.KindGeneric, Key: "channel:" + name, Title: name,
		Class: ab.ClassCollection, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (w *world) apply(t *testing.T, u topics.Update) ab.Topic {
	t.Helper()
	got, err := w.svc.Apply(ctx, personal, u)
	if err != nil {
		t.Fatal(err)
	}
	return got.Topic
}

func (w *world) post(t *testing.T, topicID, text string) ab.Post {
	t.Helper()
	p, err := w.st.AppendPost(ctx, personal, ab.Post{TopicID: topicID, Author: ab.AuthorAfi, Kind: ab.PostNew,
		Item: ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{ab.T(text)}}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(rows []wire.ThreadRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func channelNamed(l wire.ChannelsList, name string) (wire.ChannelRow, bool) {
	for _, c := range l.Channels {
		if c.Name == name {
			return c, true
		}
	}
	return wire.ChannelRow{}, false
}

var _ wire.Brain = (*brain.Brain)(nil)
var _ wire.HomeWriter = (*brain.Brain)(nil)

func TestChannelsListCountsFoldsQuietAndFiltersUnread(t *testing.T) {
	w := newWorld(t)
	*w.now = w.now.Add(-40 * 24 * time.Hour)
	w.channel(t, "legal", ab.OriginAuto) // never posted for 40 days: quiet
	old := w.channel(t, "events", ab.OriginAuto)
	*w.now = w.now.Add(40 * 24 * time.Hour)
	if _, err := w.st.ArchiveChannel(ctx, personal, old.ID, old.Rev); err != nil {
		t.Fatal(err)
	}
	w.post(t, w.trip.ID, "Return changed")

	l, err := w.b.Channels(ctx, personal, wire.ChannelsListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Archived != 1 || l.Quiet != 1 || len(l.Channels) != 4 || l.EmptyLine != "" {
		t.Fatalf("list %+v", l)
	}
	travel, _ := channelNamed(l, "travel")
	if !travel.Unread || travel.NeedsYou != 1 || travel.Threads != 1 || travel.Origin != ab.OriginAuto || travel.LastPostAt == nil {
		t.Fatalf("travel row %+v", travel)
	}
	if legal, _ := channelNamed(l, "legal"); !legal.Quiet {
		t.Fatalf("legal should fold as quiet: %+v", legal)
	}
	if news, _ := channelNamed(l, "news"); news.Origin != ab.OriginAgent || news.Quiet {
		t.Fatalf("news row %+v", news)
	}
	if last := l.Channels[len(l.Channels)-1]; last.Name != "legal" {
		t.Fatalf("quiet channels sort last, got %s", last.Name)
	}
	unread, _ := w.b.Channels(ctx, personal, wire.ChannelsListParams{UnreadOnly: true})
	if len(unread.Channels) != 1 || unread.Channels[0].Name != "travel" {
		t.Fatalf("unread only %+v", unread.Channels)
	}
}

func TestChannelsListEmptyLineWhenNoChannels(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	b := brain.New(brain.Deps{Store: st, Topics: topics.New(st)})
	l, err := b.Channels(ctx, personal, wire.ChannelsListParams{})
	if err != nil || len(l.Channels) != 0 || l.EmptyLine != brain.EmptyChannelsLine || !strings.HasPrefix(l.EmptyLine, "A channel gathers what Afi follows for you") {
		t.Fatalf("empty list %+v %v", l, err)
	}
}

func TestChannelOrdersOpenThreadsThenFoldsDoneAndReadsAgentHeader(t *testing.T) {
	w := newWorld(t)
	done := w.apply(t, topics.Update{Key: "booking:OLD", Kind: ab.KindTravel, Title: "Boston trip", Channel: "travel"})
	if _, err := w.st.UpdateTopic(ctx, personal, done.ID, done.Rev, func(x *ab.Topic) error { x.State = ab.StateResolved; return nil }); err != nil {
		t.Fatal(err)
	}
	v, err := w.b.Channel(ctx, personal, w.travel.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(v.Threads); len(got) != 2 || got[0] != w.trip.ID || got[1] != done.ID || v.Folded != 1 || v.Agent != nil {
		t.Fatalf("travel view %+v", v)
	}
	if v.Threads[1].DeskGroup != wire.GroupDone || v.Channel.Name != "travel" {
		t.Fatalf("done row %+v", v.Threads[1])
	}
	news, err := w.b.Channel(ctx, personal, w.news.ID)
	if err != nil || news.Agent == nil || news.Agent.Summary != "AI news, 5 items" {
		t.Fatalf("agent header %+v %v", news.Agent, err)
	}
	if _, err := w.b.Channel(ctx, personal, w.trip.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a thread is not a channel: %v", err)
	}
	if _, err := w.b.Channel(ctx, acme, w.travel.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope: %v", err)
	}
}

func TestThreadsListOrdersByDeskGroupAndFilters(t *testing.T) {
	w := newWorld(t)
	w.post(t, w.trip.ID, "Return changed")
	rows, err := w.b.Threads(ctx, personal, wire.ThreadsListParams{})
	if err != nil {
		t.Fatal(err)
	}
	got := ids(rows)
	if len(got) != 4 || got[0] != w.trip.ID || got[1] != w.work.ID {
		t.Fatalf("order %v", got)
	}
	trip := rows[0]
	if trip.Dot != wire.DotRed || trip.DeskGroup != wire.GroupNeedsYou || trip.Channel == nil || trip.Channel.Name != "travel" ||
		trip.Replies != 1 || !trip.Unread || trip.Deadline == nil || trip.Deadline.Label != "by 10:01 am" {
		t.Fatalf("trip row %+v", trip)
	}
	if ab.Plain(trip.Fact) != "Rebook on the new return?" {
		t.Fatalf("the open ask's question is the key fact: %q", ab.Plain(trip.Fact))
	}
	work := rows[1]
	if !work.Working || work.DeskGroup != wire.GroupRunning || work.Channel != nil {
		t.Fatalf("work row %+v", work)
	}
	for _, r := range rows[2:] {
		if r.DeskGroup != wire.GroupWaiting {
			t.Fatalf("waiting row %+v", r)
		}
	}
	for _, offer := range rows {
		if offer.ID == w.offer.ID && (offer.Dot != wire.DotBlue || offer.DotWord != "waiting on @sales") {
			t.Fatalf("offer row %+v", offer)
		}
	}

	if _, err := w.st.UpdateTopic(ctx, personal, w.loose.ID, w.loose.Rev, func(x *ab.Topic) error { x.State = ab.StateResolved; return nil }); err != nil {
		t.Fatal(err)
	}
	open, _ := w.b.Threads(ctx, personal, wire.ThreadsListParams{})
	all, _ := w.b.Threads(ctx, personal, wire.ThreadsListParams{IncludeDone: true})
	if len(open) != 3 || len(all) != 4 || all[3].ID != w.loose.ID || all[3].DeskGroup != wire.GroupDone {
		t.Fatalf("includeDone: open %v all %v", ids(open), ids(all))
	}
	inMoney, _ := w.b.Threads(ctx, personal, wire.ThreadsListParams{Channel: w.money.ID})
	if len(inMoney) != 1 || inMoney[0].ID != w.offer.ID {
		t.Fatalf("channel filter %v", ids(inMoney))
	}
	waiting, _ := w.b.Threads(ctx, personal, wire.ThreadsListParams{States: []string{string(ab.StateWaitingOthers)}})
	if len(waiting) != 1 || waiting[0].ID != w.offer.ID {
		t.Fatalf("state filter %v", ids(waiting))
	}
	if _, err := w.b.Threads(ctx, acme, wire.ThreadsListParams{Channel: w.money.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope's channel: %v", err)
	}
}

// The Dot week rule: a superseded flight never reads as current anywhere,
// but the history fold keeps it.
func TestThreadViewNeverShowsASupersededValueAsCurrent(t *testing.T) {
	w := newWorld(t)
	v, err := w.b.Thread(ctx, personal, w.trip.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]string{
		"now":    ab.Plain(v.Now.Status),
		"fact":   ab.Plain(v.Row.Fact),
		"status": ab.Plain(v.Thread.Status),
	} {
		if strings.Contains(line, "AC342") {
			t.Fatalf("%s shows the superseded flight: %q", name, line)
		}
	}
	if !strings.Contains(ab.Plain(v.Now.Status), "UA902") {
		t.Fatalf("now %q lacks the current flight", ab.Plain(v.Now.Status))
	}
	for _, f := range v.Thread.Facts {
		if f.Value == "AC342" {
			t.Fatal("the thread's facts carry the superseded flight")
		}
	}
	ret := v.Body.Slots["return"]
	if ret.Value != "UA902" || len(ret.Was) != 1 || ret.Was[0] != "AC342" || v.Body.Kind != ab.KindTravel {
		t.Fatalf("return slot %+v", ret)
	}
	if v.Body.Slots["status"].Value != "cancelled" {
		t.Fatalf("status slot %+v", v.Body.Slots["status"])
	}
	var old bool
	for _, f := range v.History {
		old = old || (f.Value == "AC342" && !f.Current())
	}
	if !old || len(v.Asks) != 1 || v.Row.ID != w.trip.ID {
		t.Fatalf("history %+v asks %d", v.History, len(v.Asks))
	}
	if _, err := w.b.Thread(ctx, acme, w.trip.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope: %v", err)
	}
	if _, err := w.b.Thread(ctx, personal, w.travel.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a channel is not a thread: %v", err)
	}
}
