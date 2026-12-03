package agentjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// steerAnswer is the model's whole job after a steer of #news.
func steerAnswer(budget float64, mayAlone ...string) string {
	alone, _ := json.Marshal(append([]string{}, mayAlone...))
	return fmt.Sprintf(`{"name":"news","altNames":[],"job":"post","summary":"AI news, 5 items each weekday at 8","sources":["web","gmail"],"schedule":"0 8 * * 1-5","mayAlone":%s,"budgetUsd":%v}`, alone, budget)
}

// asked steers #news and wants the steer to wait for the person.
func (r *rig) asked(t *testing.T, ch ab.Topic, answer, text string) *ErrNeedsApproval {
	t.Helper()
	r.say(answer)
	_, err := r.jobs.Steer(context.Background(), ab.ScopePersonal, ch.ID, text)
	var na *ErrNeedsApproval
	if !errors.As(err, &na) {
		t.Fatalf("steer: %v, want it to wait for approval", err)
	}
	return na
}

func TestARaiseOfTheBudgetWaitsForThePersonsYes(t *testing.T) {
	r := newRig(t, "gmail")
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	d := wire.NeedsApprovalError(na).NeedsApproval()
	if d.PendingID == "" || d.Why == "" || d.Proposed.BudgetUSD != 5 || d.Change != "Raise the budget of #news to $5 a month?" {
		t.Fatalf("detail %+v", d)
	}
	if a, _ := r.autos.Get(before.ID); a.Revision != before.Revision {
		t.Fatalf("the automation changed before the yes: %+v", a)
	}
	again := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	if again.PendingID != na.PendingID {
		t.Fatalf("asked twice: %s then %s", na.PendingID, again.PendingID)
	}
}

func TestApproveAppliesThePendingChangeAndEarnsTrust(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	line, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true)
	if err != nil {
		t.Fatal(err)
	}
	if vs := voice.LintProse(line, voice.Update, voice.ProseContext{}); len(vs) != 0 || !strings.Contains(line, "$5 a month") {
		t.Fatalf("line %q: %v", line, vs)
	}
	a, _ := r.autos.Get(before.ID)
	if a.Revision != before.Revision+1 || a.Limits.USD <= before.Limits.USD || a.Trust != automation.TrustAsksFirst {
		t.Fatalf("automation after approve %+v", a)
	}
	ch2, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ch.ID)
	if job := ch2.Rule.Agent; job.BudgetUSD != 5 || job.AutomationID != before.ID {
		t.Fatalf("job after approve %+v", job)
	}
	posts, _ := r.st.Posts(ctx, ab.ScopePersonal, ch.ID, 0, 10)
	if len(posts) != 1 || ab.Plain(posts[0].Item.Head) != line {
		t.Fatalf("posts %+v", posts)
	}
	tl, err := r.st.TrustOf(ctx, ab.ScopePersonal, ActionSteer)
	if err != nil || tl.Level != automation.TrustEarning || tl.Approved != 1 {
		t.Fatalf("trust %+v %v; want one approval, earning", tl, err)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true); !errors.Is(err, store.ErrStale) {
		t.Fatalf("second approve: %v, want stale", err)
	}
}

func TestApproveNeverPassesTheHardMax(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(50), "spend up to $50 a month")
	if na.Proposed.BudgetUSD != MaxBudgetUSD {
		t.Fatalf("proposed %v, want the cap %v", na.Proposed.BudgetUSD, MaxBudgetUSD)
	}
	// A proposal over the cap that reached the table some other way is refused.
	over := *ch.Rule.Agent
	over.BudgetUSD = 50
	raw, _ := json.Marshal(over)
	p, err := r.st.ProposePending(ctx, ab.ScopePersonal, store.PendingChange{ChannelID: ch.ID, Proposed: raw, Why: "x", Hash: "over", BaseRev: before.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, p.ID, true); err == nil {
		t.Fatal("approved a budget over the cap")
	}
	if a, _ := r.autos.Get(before.ID); a.Revision != before.Revision {
		t.Fatalf("the automation changed: %+v", a)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true); err != nil {
		t.Fatal(err)
	}
	if ch2, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ch.ID); ch2.Rule.Agent.BudgetUSD != MaxBudgetUSD {
		t.Fatalf("budget %v", ch2.Rule.Agent.BudgetUSD)
	}
}

func TestApprovingAnActionAloneGrantsOnlyThatAction(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(2, "archive"), "archive the old ones without asking")
	if na.Change != "Let #news archive without asking you?" {
		t.Fatalf("change %q", na.Change)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true); err != nil {
		t.Fatal(err)
	}
	ch2, _ := r.st.GetTopic(ctx, ab.ScopePersonal, ch.ID)
	if !slices.Equal(ch2.Rule.Agent.MayAlone, []string{"archive"}) {
		t.Fatalf("mayAlone %v", ch2.Rule.Agent.MayAlone)
	}
	if a, _ := r.autos.Get(before.ID); a.Trust != automation.TrustAsksFirst || !strings.Contains(a.Action.Do, "archive") {
		t.Fatalf("automation %+v", a)
	}
}

func TestNotNowIsRememberedAndPostsNothing(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	line, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, false)
	if err != nil || line != "" {
		t.Fatalf("decline %q %v", line, err)
	}
	if posts, _ := r.st.Posts(ctx, ab.ScopePersonal, ch.ID, 0, 10); len(posts) != 0 {
		t.Fatalf("posted %+v", posts)
	}
	r.say(steerAnswer(5))
	line, err = r.jobs.Steer(ctx, ab.ScopePersonal, ch.ID, "spend up to $5 a month")
	if err != nil || !strings.Contains(line, "not now") {
		t.Fatalf("asked again: %q %v", line, err)
	}
	if a, _ := r.autos.Get(before.ID); a.Revision != before.Revision {
		t.Fatalf("the automation changed: %+v", a)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true); !errors.Is(err, store.ErrStale) {
		t.Fatalf("approve after not now: %v, want stale", err)
	}
}

func TestApproveIsStaleOnceTheJobMovedOn(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, before := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	r.say(`{"name":"news","altNames":[],"job":"post","summary":"AI news, 5 items each weekday at 9","sources":["web","gmail"],"schedule":"0 9 * * 1-5","mayAlone":[],"budgetUsd":2}`)
	ch, _ = r.st.GetTopic(ctx, ab.ScopePersonal, ch.ID)
	if _, err := r.jobs.Steer(ctx, ab.ScopePersonal, ch.ID, "make it 9"); err != nil {
		t.Fatal(err)
	}
	moved, _ := r.autos.Get(before.ID)
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, na.PendingID, true); !errors.Is(err, store.ErrStale) {
		t.Fatalf("approve over a moved job: %v, want stale", err)
	}
	if a, _ := r.autos.Get(before.ID); a.Revision != moved.Revision {
		t.Fatalf("the automation changed: %+v", a)
	}
}

func TestApproveKeepsTheScopeWall(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	ch, _ := r.create(t, newsAnswer, newsSentence)
	na := r.asked(t, ch, steerAnswer(5), "spend up to $5 a month")
	if _, err := r.jobs.Approve(ctx, ab.OrgScope("acme"), ch.ID, na.PendingID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("approve across the wall: %v", err)
	}
	other, _ := r.create(t, strings.Replace(newsAnswer, `"name":"news"`, `"name":"learning"`, 1), "track papers every weekday at 8")
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, other.ID, na.PendingID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("approve on another channel: %v", err)
	}
	if _, err := r.jobs.Approve(ctx, ab.ScopePersonal, ch.ID, "pend_nope", true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("approve an unknown change: %v", err)
	}
}

func TestANameClashSuggestsFreeNames(t *testing.T) {
	r := newRig(t, "gmail")
	ctx := context.Background()
	if _, err := r.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Key: "c:news", Title: "news", Class: ab.ClassCollection, Origin: ab.OriginAuto}); err != nil {
		t.Fatal(err)
	}
	r.say(`{"name":"news","altNames":[],"job":"post","summary":"AI news","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":1}`)
	_, err := r.jobs.Draft(ctx, ab.ScopePersonal, newsSentence)
	var nt wire.NameTakenError
	if !errors.As(err, &nt) {
		t.Fatalf("err %v, want a typed name clash", err)
	}
	got, ok := nt.NameTaken()
	if !ok || got.Taken != "news" || !slices.Equal(got.Suggestions, []string{"ainews", "mynews"}) {
		t.Fatalf("clash %+v %v", got, ok)
	}
}
