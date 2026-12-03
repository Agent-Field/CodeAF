package run

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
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

// fakeModel answers by the first subject fragment found in the prompt.
type fakeModel struct {
	mu      sync.Mutex
	answers map[string]string
	cost    float64
	calls   []string
}

func (m *fakeModel) Complete(_ context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for frag, raw := range m.answers {
		if strings.Contains(req.User, frag) {
			m.calls = append(m.calls, frag)
			return []byte(raw), triage.Usage{Model: triage.Model, CostUSD: m.cost}, nil
		}
	}
	m.calls = append(m.calls, "?")
	return []byte(`{"kind":"fyi","confidence":0.9,"topic":{"key":"","title":"","match":null},"facts":[]}`), triage.Usage{Model: triage.Model, CostUSD: m.cost}, nil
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
