package agentjob

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

var t0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

// fakeAutomations is the automation store's door, in memory, holding every
// automation to the real admission law (Validate) and the real revisions.
type fakeAutomations struct {
	mu        sync.Mutex
	now       func() time.Time
	all       map[string]automation.Automation
	runs      map[string][]automation.Run
	createErr error
	updates   int
}

func newFakeAutomations(now func() time.Time) *fakeAutomations {
	return &fakeAutomations{now: now, all: map[string]automation.Automation{}, runs: map[string][]automation.Run{}}
}

func (f *fakeAutomations) Create(a automation.Automation) (automation.Automation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return automation.Automation{}, f.createErr
	}
	if err := a.Validate(); err != nil {
		return automation.Automation{}, err
	}
	if a.ID == "" {
		a.ID = fmt.Sprintf("auto-%d", len(f.all)+1)
	}
	if _, ok := f.all[a.ID]; ok {
		return automation.Automation{}, errors.New("taken")
	}
	next, err := a.Schedule.First(f.now())
	if err != nil {
		return automation.Automation{}, err
	}
	if a.Status != automation.StatusProposed {
		a.Status = automation.StatusActive
	}
	a.Next, a.Revision, a.Created, a.Updated = next, 1, f.now(), f.now()
	f.all[a.ID] = a
	return a, nil
}

func (f *fakeAutomations) Get(id string) (automation.Automation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.all[id]
	if !ok {
		return automation.Automation{}, automation.ErrNotFound
	}
	return a, nil
}

func (f *fakeAutomations) UpdateIf(a automation.Automation, revision int64) (automation.Automation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cur, ok := f.all[a.ID]
	if !ok {
		return automation.Automation{}, automation.ErrNotFound
	}
	if cur.Revision != revision {
		return automation.Automation{}, automation.ErrOrderRevision
	}
	if err := a.Validate(); err != nil {
		return automation.Automation{}, err
	}
	// The ladder is the store's to move, never an edit's.
	a.Trust, a.Approved, a.Status = cur.Trust, cur.Approved, cur.Status
	a.Revision = cur.Revision + 1
	if next, err := a.Schedule.First(f.now()); err == nil {
		a.Next = next
	}
	f.all[a.ID] = a
	f.updates++
	return a, nil
}

func (f *fakeAutomations) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.all[id]; !ok {
		return automation.ErrNotFound
	}
	delete(f.all, id)
	return nil
}

func (f *fakeAutomations) Runs(id string, limit int) ([]automation.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]automation.Run(nil), f.runs[id]...), nil
}

func (f *fakeAutomations) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.all)
}

// fakeCompleter answers from a script and records every request.
type fakeCompleter struct {
	answers []string
	cost    float64
	calls   []wire.TextRequest
}

func (c *fakeCompleter) Text(_ context.Context, req wire.TextRequest) (string, float64, error) {
	c.calls = append(c.calls, req)
	if len(c.answers) == 0 {
		return "", 0, errors.New("no answer scripted")
	}
	a := c.answers[0]
	c.answers = c.answers[1:]
	return a, c.cost, nil
}

type rig struct {
	st    *store.Store
	autos *fakeAutomations
	model *fakeCompleter
	jobs  *Jobs
	now   time.Time
}

func newRig(t *testing.T, connected ...string) *rig {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{st: st, model: &fakeCompleter{cost: 0.0004}, now: t0}
	st.SetClock(func() time.Time { return r.now })
	r.autos = newFakeAutomations(func() time.Time { return r.now })
	r.jobs = New(Deps{
		Store: st, Automations: r.autos, Completer: r.model,
		Connected: func(context.Context) []string { return connected },
		Now:       func() time.Time { return r.now },
		Workspace: "/home/someone", Zone: "UTC",
	})
	return r
}

func (r *rig) say(answers ...string) { r.model.answers = append(r.model.answers, answers...) }

const newsAnswer = `{"name":"news","altNames":[],"job":"post","summary":"AI news, 5 items each weekday at 8","sources":["web","gmail"],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":0}`

const newsSentence = "track AI news, 5 items every weekday at 8"

func channelNames(t *testing.T, st *store.Store, scope ab.Scope) []string {
	t.Helper()
	cs, err := st.ListTopics(context.Background(), scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, c.Title)
	}
	return out
}

func TestDraftKeepsConnectedSourcesQuotesItsSpendAndCreatesNothing(t *testing.T) {
	r := newRig(t, "gmail", "calendar")
	r.say(newsAnswer)
	d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, newsSentence)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "news" || d.Job != ab.JobPost || d.Sentence != newsSentence || d.Schedule != "0 8 * * 1-5" {
		t.Fatalf("draft %+v", d)
	}
	if fmt.Sprint(d.Sources) != "[gmail]" || fmt.Sprint(d.Missing) != "[web]" {
		t.Fatalf("sources %v missing %v, want [gmail] [web]", d.Sources, d.Missing)
	}
	if d.BudgetUSD != DefaultBudgetUSD || d.QuoteUSD != 0.0004 || len(d.MayAlone) != 0 {
		t.Fatalf("budget %v quote %v mayAlone %v", d.BudgetUSD, d.QuoteUSD, d.MayAlone)
	}
	if len(r.model.calls) != 1 || len(r.model.calls[0].Schema) == 0 || r.model.calls[0].MaxTokens <= 0 {
		t.Fatalf("model calls %+v, want one schema call", r.model.calls)
	}
	if r.autos.count() != 0 || len(channelNames(t, r.st, ab.ScopePersonal)) != 0 {
		t.Fatal("a draft created something")
	}
}

func TestDraftValidatesWhatTheModelProposed(t *testing.T) {
	cases := []struct {
		name, sentence, answer string
		check                  func(t *testing.T, d wire.Draft, err error)
	}{
		{"budget clamped to the cap", newsSentence,
			`{"name":"news","job":"post","summary":"AI news","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":500}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err != nil || d.BudgetUSD != MaxBudgetUSD {
					t.Fatalf("budget %v, %v; want %v", d.BudgetUSD, err, MaxBudgetUSD)
				}
			}},
		{"a bad name falls to the next candidate", newsSentence,
			`{"name":"ai-news","altNames":["news2","learning"],"job":"post","summary":"AI news","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err != nil || d.Name != "learning" {
					t.Fatalf("name %q, %v; want learning", d.Name, err)
				}
			}},
		{"no usable name is refused", newsSentence,
			`{"name":"ai news 2026","job":"post","summary":"AI news","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				var ne *NameError
				if !errors.As(err, &ne) || ne.Taken {
					t.Fatalf("err %v, want a NameError that is not a clash", err)
				}
			}},
		{"mayAlone the sentence never granted is dropped", "watch my mail for invoices",
			`{"name":"money","job":"watch","summary":"Invoices as they arrive","sources":["gmail"],"schedule":"1h","mayAlone":["archive"],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err != nil || len(d.MayAlone) != 0 {
					t.Fatalf("mayAlone %v, %v; want none", d.MayAlone, err)
				}
			}},
		{"mayAlone the sentence grants is kept", "watch my mail for invoices and archive them without asking",
			`{"name":"money","job":"watch","summary":"Invoices as they arrive","sources":["gmail"],"schedule":"1h","mayAlone":["archive","reply"],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err != nil || fmt.Sprint(d.MayAlone) != "[archive]" {
					t.Fatalf("mayAlone %v, %v; want [archive]", d.MayAlone, err)
				}
			}},
		{"a grant word does not grant an action the sentence never names", "post AI news automatically each day",
			`{"name":"news","job":"post","summary":"AI news each day","sources":[],"schedule":"0 8 * * *","mayAlone":["post_reply","a","auto"],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err != nil || len(d.MayAlone) != 0 {
					t.Fatalf("mayAlone %v, %v; want none", d.MayAlone, err)
				}
			}},
		{"a schedule the clock cannot read is refused", newsSentence,
			`{"name":"news","job":"post","summary":"AI news","sources":[],"schedule":"weekdays at 8","mayAlone":[],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err == nil {
					t.Fatalf("draft %+v accepted an unreadable schedule", d)
				}
			}},
		{"an unknown job is refused", newsSentence,
			`{"name":"news","job":"send","summary":"AI news","sources":[],"schedule":"1h","mayAlone":[],"budgetUsd":1}`,
			func(t *testing.T, d wire.Draft, err error) {
				if err == nil {
					t.Fatal("an unknown job was accepted")
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "gmail")
			r.say(c.answer)
			d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, c.sentence)
			c.check(t, d, err)
		})
	}
}

func TestDraftNameClashWithAnExistingChannel(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	if _, err := r.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Key: "c:news", Title: "news", Class: ab.ClassCollection, Origin: ab.OriginAuto}); err != nil {
		t.Fatal(err)
	}
	r.say(`{"name":"news","altNames":["news"],"job":"post","summary":"AI news","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":1}`)
	_, err := r.jobs.Draft(ctx, ab.ScopePersonal, newsSentence)
	var ne *NameError
	if !errors.As(err, &ne) || !ne.Taken || ne.Name != "news" {
		t.Fatalf("err %v, want the clash on news", err)
	}
}

func (r *rig) draft(t *testing.T, answer, sentence string) wire.Draft {
	t.Helper()
	r.say(answer)
	d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, sentence)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (r *rig) create(t *testing.T, answer, sentence string) (ab.Topic, automation.Automation) {
	t.Helper()
	ctx := context.Background()
	chID, autoID, err := r.jobs.Create(ctx, ab.ScopePersonal, r.draft(t, answer, sentence))
	if err != nil {
		t.Fatal(err)
	}
	ch, err := r.st.GetTopic(ctx, ab.ScopePersonal, chID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.autos.Get(autoID)
	if err != nil {
		t.Fatal(err)
	}
	return ch, a
}

func TestCreateMakesAChannelBackedByARealAutomation(t *testing.T) {
	r := newRig(t, "gmail")
	ch, a := r.create(t, newsAnswer, newsSentence)
	if ch.Class != ab.ClassCollection || ch.Origin != ab.OriginAgent || ch.Title != "news" || ch.Rule == nil || ch.Rule.Agent == nil {
		t.Fatalf("channel %+v", ch)
	}
	job := ch.Rule.Agent
	if job.AutomationID != a.ID || ch.Rule.AutomationID != a.ID || job.Summary != "AI news, 5 items each weekday at 8" {
		t.Fatalf("job %+v rule %+v automation %s", job, ch.Rule, a.ID)
	}
	if a.Kind() != automation.KindWork || a.Trust != automation.TrustAsksFirst || a.Status != automation.StatusActive {
		t.Fatalf("automation kind %s trust %s status %s", a.Kind(), a.Trust, a.Status)
	}
	if a.Schedule.Every != "0 8 * * 1-5" || a.Schedule.Zone != "UTC" || a.Words != newsSentence || a.Workspace != "/home/someone" || a.AnswersIn != automation.ScopeNotHere {
		t.Fatalf("automation %+v", a)
	}
	// Twenty-odd weekday runs a month share the $2 budget.
	if a.Limits.USD <= 0 || a.Limits.USD > DefaultBudgetUSD/20 {
		t.Fatalf("per-run limit %v from a $2 monthly budget", a.Limits.USD)
	}
	got, err := r.jobs.ChannelOf(context.Background(), ab.ScopePersonal, a.ID)
	if err != nil || got.ID != ch.ID {
		t.Fatalf("ChannelOf = %v, %v; want %s", got.ID, err, ch.ID)
	}
}

func TestCreateWatchLooksAtTheSignalStream(t *testing.T) {
	r := newRig(t, "gmail")
	_, a := r.create(t, `{"name":"money","job":"watch","summary":"Invoices as they arrive","sources":["gmail"],"schedule":"","mayAlone":[],"budgetUsd":1}`, "watch my mail for invoices")
	if a.Kind() != automation.KindWatch || a.Look.Tool != LookTool || a.Look.Condition == "" || a.Schedule.Every != DefaultWatchEvery {
		t.Fatalf("watch automation %+v look %+v", a, a.Look)
	}
}

func TestCreateRechecksTheDraftItIsSent(t *testing.T) {
	r := newRig(t, "gmail")
	d := r.draft(t, newsAnswer, newsSentence)
	d.BudgetUSD, d.MayAlone, d.Sources = 1000, []string{"send"}, []string{"gmail", "slack"}
	chID, _, err := r.jobs.Create(context.Background(), ab.ScopePersonal, d)
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := r.st.GetTopic(context.Background(), ab.ScopePersonal, chID)
	job := ch.Rule.Agent
	if job.BudgetUSD != MaxBudgetUSD || len(job.MayAlone) != 0 || fmt.Sprint(job.Sources) != "[gmail]" || fmt.Sprint(job.Missing) != "[slack web]" {
		t.Fatalf("job %+v", job)
	}
}

func TestCreateIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	t.Run("the automation fails", func(t *testing.T) {
		r := newRig(t, "gmail")
		d := r.draft(t, newsAnswer, newsSentence)
		r.autos.createErr = errors.New("store refused")
		if _, _, err := r.jobs.Create(ctx, ab.ScopePersonal, d); err == nil {
			t.Fatal("create succeeded without its automation")
		}
		if names := channelNames(t, r.st, ab.ScopePersonal); len(names) != 0 {
			t.Fatalf("channels left behind: %v", names)
		}
	})
	t.Run("the channel fails", func(t *testing.T) {
		r := newRig(t, "gmail")
		d := r.draft(t, newsAnswer, newsSentence)
		if _, err := r.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Key: "c:news", Title: "news", Class: ab.ClassCollection, Origin: ab.OriginAuto}); err != nil {
			t.Fatal(err)
		}
		_, _, err := r.jobs.Create(ctx, ab.ScopePersonal, d)
		var ne *NameError
		if !errors.As(err, &ne) || !ne.Taken {
			t.Fatalf("err %v, want the name clash", err)
		}
		if n := r.autos.count(); n != 0 {
			t.Fatalf("%d automations left behind", n)
		}
	})
}

func TestSteerUpdatesTheAutomationAndPostsTheChange(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	r.say(`{"name":"news","altNames":[],"job":"post","summary":"AI and robotics news, 5 items each weekday at 9","sources":["web","gmail"],"schedule":"0 9 * * 1-5","mayAlone":[],"budgetUsd":0}`)
	line, err := r.jobs.Steer(ctx, ab.ScopePersonal, ch.ID, "also cover robotics, and make it 9")
	if err != nil {
		t.Fatal(err)
	}
	if vs := voice.LintProse(line, voice.Update, voice.ProseContext{}); len(vs) != 0 || !strings.Contains(line, "#news") {
		t.Fatalf("line %q: %v", line, vs)
	}
	a, _ := r.autos.Get(before.ID)
	if a.Schedule.Every != "0 9 * * 1-5" || a.Revision != before.Revision+1 || a.Trust != automation.TrustAsksFirst || a.Limits.USD != before.Limits.USD {
		t.Fatalf("automation after steer %+v", a)
	}
	ch2, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ch.ID)
	if job := ch2.Rule.Agent; job.Summary != "AI and robotics news, 5 items each weekday at 9" || job.BudgetUSD != DefaultBudgetUSD || job.AutomationID != a.ID || job.Sentence != newsSentence {
		t.Fatalf("job after steer %+v", job)
	}
	posts, err := r.st.Posts(ctx, ab.ScopePersonal, ch.ID, 0, 10)
	if err != nil || len(posts) != 1 || posts[0].Author != ab.AuthorAfi || ab.Plain(posts[0].Item.Head) != line {
		t.Fatalf("posts %+v, %v; want Afi's one line %q", posts, err, line)
	}
}

func TestSteerRefusesToLoosenTheJob(t *testing.T) {
	cases := []struct{ name, answer string }{
		{"a budget past the cap", `{"name":"news","altNames":[],"job":"post","summary":"AI news, 5 items each weekday at 8","sources":["gmail"],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":50}`},
		{"an action alone", `{"name":"news","altNames":[],"job":"post","summary":"AI news, 5 items each weekday at 8","sources":["gmail"],"schedule":"0 8 * * 1-5","mayAlone":["reply"],"budgetUsd":2}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "gmail")
			ctx := context.Background()
			ch, before := r.create(t, newsAnswer, newsSentence)
			r.say(c.answer)
			_, err := r.jobs.Steer(ctx, ab.ScopePersonal, ch.ID, "spend up to $50 and reply for me without asking")
			var na *ErrNeedsApproval
			if !errors.As(err, &na) || na.Why == "" || na.Proposed.AutomationID != before.ID {
				t.Fatalf("err %v, want ErrNeedsApproval with the proposal", err)
			}
			if a, _ := r.autos.Get(before.ID); a.Revision != before.Revision || r.autos.updates != 0 {
				t.Fatalf("the automation changed: %+v", a)
			}
			if posts, _ := r.st.Posts(ctx, ab.ScopePersonal, ch.ID, 0, 10); len(posts) != 0 {
				t.Fatalf("posted %+v", posts)
			}
		})
	}
}

func TestHeaderReadsTheJobAndItsAutomation(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, a := r.create(t, newsAnswer, newsSentence)
	r.autos.mu.Lock()
	cur := r.autos.all[a.ID]
	cur.Trust, cur.Approved = automation.TrustEarning, 2
	r.autos.all[a.ID] = cur
	r.autos.runs[a.ID] = []automation.Run{
		{ID: 3, AutomationID: a.ID, Finished: t0.Add(-time.Hour), USD: 0.05},
		{ID: 2, AutomationID: a.ID, Finished: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), USD: 0.07},
		{ID: 1, AutomationID: a.ID, Finished: time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), USD: 1},
	}
	r.autos.mu.Unlock()
	h, err := r.jobs.Header(ctx, ab.ScopePersonal, ch.ID)
	if err != nil || h == nil {
		t.Fatalf("header %v, %v", h, err)
	}
	if h.Job != ab.JobPost || h.Summary != "AI news, 5 items each weekday at 8" || fmt.Sprint(h.Sources) != "[gmail]" || fmt.Sprint(h.Missing) != "[web]" {
		t.Fatalf("header %+v", h)
	}
	if h.NextRunAt == nil || !h.NextRunAt.Equal(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("next run %v, want Thu 3 Dec 08:00", h.NextRunAt)
	}
	if h.Trust != "earning" || h.Approved != 2 || h.BudgetUSD != DefaultBudgetUSD || h.SpendMonthUSD < 0.1199 || h.SpendMonthUSD > 0.1201 {
		t.Fatalf("trust %s approved %d budget %v spend %v", h.Trust, h.Approved, h.BudgetUSD, h.SpendMonthUSD)
	}
	auto, err := r.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Key: "c:travel", Title: "travel", Class: ab.ClassCollection, Origin: ab.OriginAuto})
	if err != nil {
		t.Fatal(err)
	}
	if h, err := r.jobs.Header(ctx, ab.ScopePersonal, auto.ID); h != nil || err != nil {
		t.Fatalf("a non-agent channel's header = %v, %v; want nil, nil", h, err)
	}
}

func TestRecordRunWritesThreadsIntoTheChannel(t *testing.T) {
	at := t0.Add(-time.Hour)
	items := []RunItem{
		{Key: "story-1", Title: "Open model tops the leaderboard", Summary: "A new open model leads the benchmark."},
		{Key: "story-2", Title: "Robot arm learns to fold", Kind: "nonsense", Facts: map[string]string{"status": "Demo video out", "bogus": "x"}},
	}
	t.Run("a thread per item", func(t *testing.T) {
		r := newRig(t, "gmail")
		ctx := context.Background()
		ch, _ := r.create(t, newsAnswer, newsSentence)
		ids, err := r.jobs.RecordRun(ctx, ab.ScopePersonal, ch.ID, RunOutput{At: at, Items: items})
		if err != nil || len(ids) != 2 {
			t.Fatalf("ids %v, %v", ids, err)
		}
		for i, id := range ids {
			th, err := r.st.GetTopic(ctx, ab.ScopePersonal, id)
			if err != nil || th.Channel != ch.ID || !th.CreatedAt.Equal(at) || th.Title != items[i].Title || th.Class != ab.ClassCase {
				t.Fatalf("thread %d: %+v, %v", i, th, err)
			}
		}
		th, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ids[1])
		if f, ok := th.CurrentFact("status"); !ok || f.Value != "Demo video out" || th.Kind != ab.KindGeneric {
			t.Fatalf("second thread facts %+v kind %s", th.Facts, th.Kind)
		}
		// The same story on the next run is the same thread.
		again, err := r.jobs.RecordRun(ctx, ab.ScopePersonal, ch.ID, RunOutput{At: t0, Items: items[:1]})
		if err != nil || len(again) != 1 || again[0] != ids[0] {
			t.Fatalf("again %v, %v; want %s", again, err, ids[0])
		}
	})
	t.Run("one digest thread per run", func(t *testing.T) {
		r := newRig(t, "gmail")
		ctx := context.Background()
		ch, _ := r.create(t, newsAnswer, newsSentence)
		ids, err := r.jobs.RecordRun(ctx, ab.ScopePersonal, ch.ID, RunOutput{At: at, Items: items, Digest: true})
		if err != nil || len(ids) != 1 {
			t.Fatalf("ids %v, %v", ids, err)
		}
		th, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ids[0])
		if th.Channel != ch.ID || !th.CreatedAt.Equal(at) {
			t.Fatalf("digest thread %+v", th)
		}
		posts, err := r.st.Posts(ctx, ab.ScopePersonal, ids[0], 0, 10)
		if err != nil || len(posts) != 1 || posts[0].Kind != ab.PostDigest || !posts[0].At.Equal(at) {
			t.Fatalf("digest posts %+v, %v", posts, err)
		}
		detail := ab.Plain(posts[0].Item.Detail)
		if !strings.Contains(detail, items[0].Title) || !strings.Contains(detail, items[1].Title) {
			t.Fatalf("digest detail %q", detail)
		}
	})
}

func TestTheScopeWall(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	org := ab.OrgScope("acme")
	ch, _ := r.create(t, newsAnswer, newsSentence)
	if _, err := r.jobs.Header(ctx, org, ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("header across the wall: %v", err)
	}
	if _, err := r.jobs.Steer(ctx, org, ch.ID, "also robotics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("steer across the wall: %v", err)
	}
	if _, err := r.jobs.RecordRun(ctx, org, ch.ID, RunOutput{At: t0, Items: []RunItem{{Key: "k", Title: "x"}}}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("record across the wall: %v", err)
	}
	if _, err := r.jobs.Draft(ctx, org, newsSentence); !errors.Is(err, ab.ErrScopeWall) {
		t.Fatalf("draft in an org: %v", err)
	}
	if _, _, err := r.jobs.Create(ctx, org, wire.Draft{AgentJob: *ch.Rule.Agent, Name: "other"}); !errors.Is(err, ab.ErrScopeWall) {
		t.Fatalf("create in an org: %v", err)
	}
	if len(r.model.calls) != 1 {
		t.Fatalf("the wall spent on the model: %d calls", len(r.model.calls))
	}
}

func TestOnRunRecordsADoneRunOfAnAgentAutomation(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, a := r.create(t, newsAnswer, newsSentence)
	detail := `Here is the run. {"digest": false, "items": [{"key": "s1", "title": "Open model tops the leaderboard", "summary": "It leads."}]}`
	ids, err := r.jobs.OnRun(ctx, automation.Run{AutomationID: a.ID, Phase: automation.PhaseOver, Outcome: automation.OutcomeDone, Finished: t0, Detail: detail})
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids %v, %v", ids, err)
	}
	if th, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ids[0]); th.Channel != ch.ID || !th.CreatedAt.Equal(t0) {
		t.Fatalf("thread %+v", th)
	}
	for _, run := range []automation.Run{
		{AutomationID: "someone-else", Phase: automation.PhaseOver, Outcome: automation.OutcomeDone, Detail: detail},
		{AutomationID: a.ID, Phase: automation.PhaseOver, Outcome: automation.OutcomeIncomplete, Detail: detail},
	} {
		if ids, err := r.jobs.OnRun(ctx, run); ids != nil || err != nil {
			t.Fatalf("run %+v wrote %v, %v", run, ids, err)
		}
	}
}
