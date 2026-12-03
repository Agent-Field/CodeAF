package run

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var toronto = time.FixedZone("EST", -5*3600)

// t0 is a Monday noon in Toronto: outside quiet hours.
var t0 = time.Date(2026, 11, 23, 12, 0, 0, 0, toronto)

// fakeSource hands out queued signals once; the cursor is how many it gave.
type fakeSource struct {
	name string
	mu   sync.Mutex
	all  []ab.Signal
}

func (f *fakeSource) Name() string { return f.name }

func (f *fakeSource) Poll(_ context.Context, cursor string) ([]ab.Signal, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range cursor {
		n = n*10 + int(c-'0')
	}
	out := append([]ab.Signal(nil), f.all[n:]...)
	return out, itoa(len(f.all)), nil
}

func (f *fakeSource) push(s ...ab.Signal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.all = append(f.all, s...)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

// testRates is an invented model at invented prices.
var testRates = triage.Rates{Model: "vendor/model-a", InPerM: 0.05, OutPerM: 0.5}

// fakeModel answers by the first subject fragment found in the prompt. It
// is priced at testRates unless unpriced.
type fakeModel struct {
	mu       sync.Mutex
	answers  map[string]string
	cost     float64
	calls    []string
	unpriced bool
}

func (m *fakeModel) Rates(context.Context) (triage.Rates, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unpriced {
		return triage.Rates{}, nil
	}
	return testRates, nil
}

func (m *fakeModel) Complete(_ context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	subject := req.User
	if i := strings.Index(subject, "subject: "); i >= 0 {
		subject = subject[i:]
		if j := strings.Index(subject, "\n"); j >= 0 {
			subject = subject[:j+1]
		}
	}
	for frag, raw := range m.answers {
		if strings.Contains(subject, frag) {
			m.calls = append(m.calls, frag)
			return []byte(raw), triage.Usage{Model: testRates.Model, CostUSD: m.cost}, nil
		}
	}
	m.calls = append(m.calls, "?")
	return []byte(`{"kind":"fyi","confidence":0.9,"topic":{"key":"","title":"","match":null},"facts":[]}`), triage.Usage{Model: testRates.Model, CostUSD: m.cost}, nil
}

// fakeHome records the home rows the runner writes.
type fakeHome struct {
	mu   sync.Mutex
	rows []wire.HomeItem
}

func (h *fakeHome) PostThreadRow(_ context.Context, _ ab.Scope, threadID, leadIn, group string, at time.Time) (wire.HomeItem, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	it := wire.HomeItem{Seq: int64(len(h.rows) + 1), At: at, Type: wire.HomeThreadRow, Author: ab.AuthorAfi, LeadIn: leadIn, ThreadID: threadID, Group: group}
	h.rows = append(h.rows, it)
	return it, nil
}

func (h *fakeHome) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rows)
}

type rig struct {
	t     *testing.T
	st    *store.Store
	src   *fakeSource
	model *fakeModel
	home  *fakeHome
	r     *Runner
	now   time.Time
	pings []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	g := &rig{t: t, st: st, src: &fakeSource{name: ab.SourceGmail}, model: &fakeModel{answers: map[string]string{}, cost: 0.0002},
		home: &fakeHome{}, now: t0}
	st.SetClock(func() time.Time { return g.now })
	g.r = New(Deps{Store: st, Topics: topics.New(st), Registry: ab.Default, Sources: []ab.Source{g.src},
		Completer: g.model, Home: g.home, Now: func() time.Time { return g.now }, Loc: toronto,
		Ping: func(_ context.Context, _ ab.Scope, threadID, _ string) error {
			g.pings = append(g.pings, threadID)
			return nil
		}})
	return g
}

func (g *rig) step() wire.StepResult {
	g.t.Helper()
	res, err := g.r.Step(context.Background(), ab.ScopePersonal, g.now)
	if err != nil {
		g.t.Fatalf("step: %v", err)
	}
	return res
}

func mail(ext, subject, body string, headers map[string]string, at time.Time) ab.Signal {
	return ab.Signal{Source: ab.SourceGmail, ExternalID: ext, Version: "1", OccurredAt: at, ThreadKey: ext,
		Actors: []string{"Sender <someone@example.test>"}, Subject: subject, Body: body, Headers: headers}
}

func (g *rig) openThreads() []ab.Topic {
	g.t.Helper()
	ts, err := g.st.ListTopics(context.Background(), ab.ScopePersonal, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		g.t.Fatal(err)
	}
	return ts
}

func TestStepDropsANewsletterWithoutTheModel(t *testing.T) {
	g := newRig(t)
	g.src.push(mail("m-news-1", "The Batch: issue 1000", "Today's links.", map[string]string{"List-Unsubscribe": "<mailto:u@x.test>"}, t0))
	res := g.step()
	if res.Signals != 1 || res.Dropped != 1 || res.Triaged != 0 {
		t.Fatalf("step = %+v, want 1 signal dropped", res)
	}
	if len(g.model.calls) != 0 {
		t.Fatalf("the model was called for a newsletter: %v", g.model.calls)
	}
	if n := len(g.openThreads()); n != 0 {
		t.Fatalf("a newsletter opened %d threads", n)
	}
}

const uberJSON = `{"kind":"expense","needs_you":true,"noise":false,"importance":1,"topic":{"key":"expense:uber-1129","title":"Uber C$23.40","match":null},
"facts":[{"slot":"merchant","value":"Uber","confidence":0.9},{"slot":"amount","value":"C$23.40","confidence":0.9}],
"question":"Was the C$23.40 Uber a business expense?","options":["Business","Personal"],"recommended":"Business","confidence":0.9}`

func TestStepTriagesASignalIntoAThread(t *testing.T) {
	g := newRig(t)
	g.model.answers["Uber trip"] = uberJSON
	g.src.push(mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, t0))
	res := g.step()
	if res.Signals != 1 || res.Triaged != 1 || res.Created != 1 {
		t.Fatalf("step = %+v, want one triaged signal opening a thread", res)
	}
	ts := g.openThreads()
	if len(ts) != 1 || ts[0].Key != "expense:uber-1129" || ts[0].State != ab.StateWaitingYou {
		t.Fatalf("threads = %+v", ts)
	}
	if f, ok := ts[0].CurrentFact("amount"); !ok || f.Value != "C$23.40" {
		t.Fatalf("amount fact = %+v %v", f, ok)
	}
	if g.home.count() != 1 || g.home.rows[0].ThreadID != ts[0].ID || g.home.rows[0].Group != wire.GroupNeedsYou {
		t.Fatalf("home rows = %+v, want one needs-you row", g.home.rows)
	}
	if res.SpendUSD <= 0 {
		t.Fatalf("spend not counted: %+v", res)
	}
}

func TestStepReplayedPollIsANoOp(t *testing.T) {
	g := newRig(t)
	g.model.answers["Uber trip"] = uberJSON
	sig := mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, t0)
	g.src.push(sig)
	first := g.step()
	before := g.openThreads()
	// The source delivers the same mail again (a re-poll, a push hint).
	g.src.push(sig)
	g.now = g.now.Add(2 * time.Minute)
	again := g.step()
	after := g.openThreads()
	if again.Triaged != 0 || again.Created != 0 || again.Updated != 0 || again.HomeItems != 0 || again.SpendUSD != 0 {
		t.Fatalf("replay step = %+v (first %+v), want nothing", again, first)
	}
	if len(after) != 1 || after[0].Rev != before[0].Rev {
		t.Fatalf("replay changed the thread: rev %d → %d", before[0].Rev, after[0].Rev)
	}
	if len(g.model.calls) != 1 || g.home.count() != 1 {
		t.Fatalf("model calls %v, home rows %d", g.model.calls, g.home.count())
	}
}

func receiptJSON(merchant string) string {
	return `{"kind":"expense","needs_you":false,"importance":0,"topic":{"key":"expense:` + strings.ToLower(merchant) + `","title":"` + merchant + ` receipt","match":null},
"facts":[{"slot":"merchant","value":"` + merchant + `","confidence":0.9}],"confidence":0.9}`
}

func TestStepOverBudgetLeavesSignalsForALaterStep(t *testing.T) {
	g := newRig(t)
	g.model.cost = 0.0012 // the first call's actual cost leaves no room for a second reservation
	g.r = New(Deps{Store: g.st, Topics: topics.New(g.st), Sources: []ab.Source{g.src}, Completer: g.model, Home: g.home,
		Now: func() time.Time { return g.now }, Loc: toronto, CapUSD: 0.0015})
	g.model.answers["Stripe receipt"] = receiptJSON("Stripe")
	g.model.answers["Figma receipt"] = receiptJSON("Figma")
	g.src.push(mail("m-stripe", "Your Stripe receipt", "US$49.00", nil, t0), mail("m-figma", "Your Figma receipt", "US$45.00", nil, t0.Add(time.Minute)))
	res := g.step()
	if res.Signals != 2 || res.Triaged != 1 || len(g.openThreads()) != 1 {
		t.Fatalf("over budget step = %+v, threads %d; want one triaged and one left", res, len(g.openThreads()))
	}
	spent, err := g.r.SpentToday(context.Background(), ab.ScopePersonal, g.now)
	if err != nil || spent > g.r.CapUSD() || spent <= 0 {
		t.Fatalf("spent today = %v (cap %v) %v", spent, g.r.CapUSD(), err)
	}
	// The next day the budget is fresh and the left signal is triaged.
	g.now = g.now.Add(24 * time.Hour)
	res = g.step()
	if res.Triaged != 1 || len(g.openThreads()) != 2 {
		t.Fatalf("next day step = %+v, threads %d", res, len(g.openThreads()))
	}
}

func cancelJSON(n int) string {
	return `{"kind":"travel","needs_you":true,"importance":3,"deadline":"2026-11-23T16:20:00-05:00","topic":{"key":"booking:B` + itoa(n) + `","title":"Trip ` + itoa(n) + `","match":null},
"facts":[{"slot":"status","value":"cancelled","confidence":0.9}],"question":"Rebook?","options":["Rebook","Other options"],"recommended":"Rebook","confidence":0.9}`
}

func TestStepPingsAtMostThreeADayAndNeverInQuietHours(t *testing.T) {
	g := newRig(t)
	for i := 1; i <= 5; i++ {
		g.model.answers["booking B"+itoa(i)+" "] = cancelJSON(i)
		g.src.push(mail("m-cancel-"+itoa(i), "Your booking B"+itoa(i)+" has been cancelled", "Refund pending.", nil, t0.Add(time.Duration(i)*time.Minute)))
	}
	res := g.step()
	if res.Pings != 3 || len(g.pings) != 3 {
		t.Fatalf("pings = %d (%v), want 3 of 5 same-day disruptions", res.Pings, g.pings)
	}
	rows := 0
	for _, it := range g.home.rows {
		if !strings.Contains(it.LeadIn, "#travel") { // five travel threads also earn #travel
			rows++
		}
	}
	if rows != 5 {
		t.Fatalf("home rows = %d (%+v), want all 5 (they need you)", rows, g.home.rows)
	}
	n, err := g.r.PingsToday(context.Background(), ab.ScopePersonal, g.now)
	if err != nil || n != 3 {
		t.Fatalf("pings today = %d %v", n, err)
	}

	q := newRig(t)
	q.now = time.Date(2026, 11, 23, 22, 30, 0, 0, toronto) // quiet hours
	answer := strings.ReplaceAll(cancelJSON(1), "2026-11-23T16:20:00-05:00", "2026-11-23T23:50:00-05:00")
	answer = strings.Replace(answer, `"importance":3`, `"importance":2`, 1)
	q.model.answers["booking B1 "] = answer
	q.src.push(mail("m-cancel-1", "Your booking B1 has been cancelled", "Refund pending.", nil, q.now))
	if res := q.step(); res.Pings != 0 || res.HomeItems != 1 {
		t.Fatalf("quiet-hours step = %+v, want a home row and no ping", res)
	}
}

func TestStepBelowPlacementThresholdLivesInHomeOnly(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	if _, err := g.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Class: ab.ClassCollection, Key: "channel:money", Title: "money", Origin: ab.OriginAuto}); err != nil {
		t.Fatal(err)
	}
	g.model.answers["Stripe receipt"] = receiptJSON("Stripe")
	g.model.answers["RFP"] = `{"kind":"opportunity","needs_you":false,"importance":2,"topic":{"key":"rfp:acme","title":"Acme RFP","match":null},"facts":[{"slot":"org","value":"Acme","confidence":0.9}],"confidence":0.9}`
	g.src.push(mail("m-stripe", "Your Stripe receipt", "US$49.00", nil, t0), mail("m-rfp", "Acme RFP intro", "Let's talk.", nil, t0.Add(time.Minute)))
	g.step()
	byKey := map[string]ab.Topic{}
	for _, th := range g.openThreads() {
		byKey[th.Key] = th
	}
	money, err := g.st.FindChannelByName(ctx, ab.ScopePersonal, "money")
	if err != nil {
		t.Fatal(err)
	}
	if got := byKey["expense:stripe"].Channel; got != money.ID {
		t.Fatalf("receipt channel = %q, want #money %q", got, money.ID)
	}
	if got := byKey["rfp:acme"].Channel; got != "" {
		t.Fatalf("rfp channel = %q, want home chat only", got)
	}
}

// channelAsks lists every channel_create Ask in the scope.
func (g *rig) channelAsks() []store.Ask {
	g.t.Helper()
	var out []store.Ask
	all, err := g.st.ListTopics(context.Background(), ab.ScopePersonal, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		g.t.Fatal(err)
	}
	for _, th := range all {
		asks, err := g.st.AsksOf(context.Background(), ab.ScopePersonal, th.ID)
		if err != nil {
			g.t.Fatal(err)
		}
		for _, a := range asks {
			if a.Kind == AskChannelCreate {
				out = append(out, a)
			}
		}
	}
	return out
}

func (g *rig) receipts(names ...string) {
	for i, n := range names {
		g.model.answers[n+" receipt"] = receiptJSON(n)
		g.src.push(mail("m-"+n, "Your "+n+" receipt", "Paid.", nil, g.now.Add(time.Duration(i)*time.Minute)))
	}
}

func TestEarnProposesOnceAndNeverAgainAfterNo(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	g.receipts("Stripe", "AWS", "Figma")
	g.step()
	asks := g.channelAsks()
	if len(asks) != 1 || !strings.Contains(asks[0].Question, "#money") || asks[0].ActionType != "channel_create" {
		t.Fatalf("channel asks = %+v, want one #money proposal", asks)
	}
	if vs := voice.LintProse(asks[0].Question, voice.Update, voice.ProseContext{}); len(vs) > 0 {
		t.Fatalf("earn question %q fails the prose lint: %v", asks[0].Question, vs)
	}
	anchor, err := g.st.GetTopic(ctx, ab.ScopePersonal, asks[0].TopicID)
	if err != nil || anchor.Key != "expense:figma" {
		t.Fatalf("anchor = %+v %v, want the most recent thread", anchor.Key, err)
	}
	g.now = g.now.Add(time.Hour)
	g.step()
	if n := len(g.channelAsks()); n != 1 {
		t.Fatalf("re-proposed while pending: %d asks", n)
	}
	if _, err := g.st.AnswerAsk(ctx, ab.ScopePersonal, asks[0].ID, "Not now"); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(8 * 24 * time.Hour)
	g.receipts("Notion")
	g.step()
	if n := len(g.channelAsks()); n != 1 {
		t.Fatalf("a declined name was proposed again: %d asks", n)
	}
	if _, err := g.st.FindChannelByName(ctx, ab.ScopePersonal, "money"); err == nil {
		t.Fatal("a declined channel was made")
	}
}

func TestEarnYesMakesTheChannelAndMovesTheThreads(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	g.receipts("Stripe", "AWS", "Figma")
	g.step()
	asks := g.channelAsks()
	if len(asks) != 1 {
		t.Fatalf("channel asks = %d", len(asks))
	}
	if _, err := g.st.AnswerAsk(ctx, ab.ScopePersonal, asks[0].ID, asks[0].Options[0]); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(time.Minute)
	g.step()
	money, err := g.st.FindChannelByName(ctx, ab.ScopePersonal, "money")
	if err != nil || money.Origin != ab.OriginAuto {
		t.Fatalf("money channel = %+v %v", money, err)
	}
	for _, th := range g.openThreads() {
		if th.Channel != money.ID {
			t.Fatalf("%s lives in %q, want #money", th.Key, th.Channel)
		}
	}
}

func TestEarnTrustedMakesTheChannelWithoutAsking(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	if _, err := g.st.RecordApproval(ctx, ab.ScopePersonal, "channel_create", true); err != nil {
		t.Fatal(err)
	}
	g.receipts("Stripe", "AWS", "Figma")
	g.step()
	if n := len(g.channelAsks()); n != 0 {
		t.Fatalf("trusted channel_create still asked: %d", n)
	}
	money, err := g.st.FindChannelByName(ctx, ab.ScopePersonal, "money")
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range g.openThreads() {
		if th.Channel != money.ID {
			t.Fatalf("%s lives in %q, want #money", th.Key, th.Channel)
		}
	}
}

func TestBackfillIsAsOfSilentAndRunsOnce(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	old := g.now.Add(-8 * 24 * time.Hour)
	recent := g.now.Add(-20 * time.Hour)
	g.model.answers["Uber trip"] = uberJSON
	g.model.answers["booking B1 "] = cancelJSON(1)
	g.model.answers["Stripe receipt"] = receiptJSON("Stripe")
	g.src.push(
		mail("m-news", "The Batch: issue 9", "Links.", map[string]string{"List-Unsubscribe": "<mailto:u@x.test>"}, old),
		mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, old.Add(time.Hour)),
		mail("m-stripe", "Your Stripe receipt", "US$49.00", nil, old.Add(2*time.Hour)),
		mail("m-cancel-1", "Your booking B1 has been cancelled", "Refund pending.", nil, recent),
		mail("m-ancient", "Your booking B9 has been cancelled", "Long ago.", nil, g.now.Add(-40*24*time.Hour)),
	)
	b, err := g.r.Backfill(ctx, ab.ScopePersonal, ab.SourceGmail, 30, g.now)
	if err != nil {
		t.Fatal(err)
	}
	if !b.Done || b.Signals != 4 || b.DaysCovered != 30 || b.SpendUSD <= 0 {
		t.Fatalf("backfill = %+v", b)
	}
	if len(g.pings) != 0 {
		t.Fatalf("backfill pinged: %v", g.pings)
	}
	byKey := map[string]ab.Topic{}
	for _, th := range g.openThreads() {
		byKey[th.Key] = th
	}
	uber := byKey["expense:uber-1129"]
	if !uber.CreatedAt.Equal(old.Add(time.Hour).UTC()) {
		t.Fatalf("uber thread created %v, want as of its mail %v", uber.CreatedAt, old.Add(time.Hour).UTC())
	}
	if f, ok := uber.CurrentFact("amount"); !ok || !f.RecordedAt.Equal(old.Add(time.Hour).UTC()) {
		t.Fatalf("fact recorded %v, want as of its mail", f.RecordedAt)
	}
	if len(byKey) != 3 {
		t.Fatalf("threads = %v, want uber, stripe and the recent trip (not the 40-day-old one)", byKey)
	}
	// Only the still-open, needs-you thread from the last 3 days gets one row.
	if g.home.count() != 1 || g.home.rows[0].ThreadID != byKey["booking:B1"].ID {
		t.Fatalf("home rows = %+v, want one for the recent trip", g.home.rows)
	}
	last, err := g.r.LastBackfill(ctx, ab.ScopePersonal)
	if err != nil || last == nil || *last != b {
		t.Fatalf("last backfill = %+v %v, want %+v", last, err, b)
	}
	calls := len(g.model.calls)
	again, err := g.r.Backfill(ctx, ab.ScopePersonal, ab.SourceGmail, 30, g.now.Add(time.Hour))
	if err != nil || again != b || len(g.model.calls) != calls {
		t.Fatalf("second backfill = %+v %v (calls %d → %d), want the stored result", again, err, calls, len(g.model.calls))
	}
	// Nothing is left for Step to triage, and Step never pings the history.
	g.now = g.now.Add(time.Minute)
	if res := g.step(); res.Triaged != 0 || res.Pings != 0 {
		t.Fatalf("step after backfill = %+v", res)
	}
}

// AN UNPRICED MODEL IS NEVER CALLED: a step leaves the signal untriaged
// for a later step, and a backfill refuses before it claims or fetches.
func TestAnUnpricedModelIsRefusedNotEstimatedAsFree(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	g.model.unpriced = true
	g.model.answers["Uber trip"] = uberJSON
	g.src.push(mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, t0))
	if res := g.step(); res.Triaged != 0 || res.SpendUSD != 0 || len(g.model.calls) != 0 {
		t.Fatalf("unpriced step = %+v, calls %v", res, g.model.calls)
	}
	if _, err := g.r.Backfill(ctx, ab.ScopePersonal, ab.SourceGmail, 30, g.now); !errors.Is(err, triage.ErrUnpriced) {
		t.Fatalf("unpriced backfill: %v", err)
	}
	if last, err := g.r.LastBackfill(ctx, ab.ScopePersonal); err != nil || last != nil {
		t.Fatalf("an unpriced backfill claimed a row: %+v %v", last, err)
	}
	g.model.mu.Lock()
	g.model.unpriced = false
	g.model.mu.Unlock()
	g.now = g.now.Add(time.Minute)
	if res := g.step(); res.Triaged != 1 {
		t.Fatalf("once priced, the kept signal is triaged: %+v", res)
	}
}

func TestScopeWall(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	org := ab.OrgScope("acme")
	g.model.answers["Uber trip"] = uberJSON
	g.src.push(mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, t0))
	g.step()
	mine := g.openThreads()[0]
	if _, err := g.r.Backfill(ctx, ab.ScopePersonal, ab.SourceGmail, 30, g.now); err != nil {
		t.Fatal(err)
	}

	// An org signal whose model answer names the personal thread.
	orgSrc := &fakeSource{name: ab.SourceGmail}
	orgHome := &fakeHome{}
	or := New(Deps{Store: g.st, Topics: topics.New(g.st), Sources: []ab.Source{orgSrc}, Completer: g.model, Home: orgHome,
		Now: func() time.Time { return g.now }, Loc: toronto})
	g.model.answers["Team Uber"] = strings.Replace(uberJSON, `"match":null`, `"match":"`+mine.ID+`"`, 1)
	orgSrc.push(mail("m-org-uber", "Team Uber trip", "Total C$23.40.", nil, t0))
	if _, err := or.Step(ctx, org, g.now); err != nil {
		t.Fatal(err)
	}
	after, err := g.st.GetTopic(ctx, ab.ScopePersonal, mine.ID)
	if err != nil || after.Rev != mine.Rev {
		t.Fatalf("an org signal changed the personal thread: rev %d → %d (%v)", mine.Rev, after.Rev, err)
	}
	if _, err := g.st.GetTopic(ctx, org, mine.ID); err == nil {
		t.Fatal("the personal thread reads in the org scope")
	}
	orgThreads, _ := g.st.ListTopics(ctx, org, store.ListFilter{Class: ab.ClassCase})
	if len(orgThreads) != 1 || orgThreads[0].ID == mine.ID {
		t.Fatalf("org threads = %+v", orgThreads)
	}
	for _, it := range orgHome.rows {
		if it.ThreadID == mine.ID {
			t.Fatal("the org home chat got a personal thread")
		}
	}

	// The meter reads only the asked scope.
	if b, err := or.LastBackfill(ctx, org); err != nil || b != nil {
		t.Fatalf("org backfill = %+v %v, want none", b, err)
	}
	personal, _ := g.r.SpentToday(ctx, ab.ScopePersonal, g.now)
	orgSpent, _ := or.SpentToday(ctx, org, g.now)
	// One triage each at 0.0002: neither scope sees the other's spend.
	if personal < 0.00019 || personal > 0.00021 || orgSpent < 0.00019 || orgSpent > 0.00021 {
		t.Fatalf("spend personal %v org %v", personal, orgSpent)
	}
	if _, err := g.r.Step(ctx, ab.Scope("nobody"), g.now); !errors.Is(err, ab.ErrScopeWall) {
		t.Fatalf("invalid scope step: %v", err)
	}
}
