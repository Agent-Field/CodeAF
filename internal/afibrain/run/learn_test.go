package run

import (
	"context"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

func digestJSON(n string) string {
	return `{"kind":"generic","needs_you":false,"importance":0,"topic":{"key":"digest:ledgerly-` + n + `","title":"Ledgerly digest #` + n + `","match":null},
"facts":[{"slot":"status","value":"12 new posts","confidence":0.9}],"confidence":0.9}`
}

func digest(n string, at time.Time) ab.Signal {
	return ab.Signal{Source: ab.SourceGmail, ExternalID: "m-digest-" + n, Version: "1", OccurredAt: at, ThreadKey: "m-digest-" + n,
		Actors: []string{"Ledgerly Community <digest@ledgerly.example>"}, Subject: "Ledgerly community digest #" + n, Body: "12 new posts."}
}

// You dismissed this kind from this sender twice in four weeks: the third
// one is filed silently (no home row, no post, never on Today).
func TestStepQuietsAKindYouDismissedTwice(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	for _, n := range []string{"41", "42", "43"} {
		g.model.answers["digest #"+n] = digestJSON(n)
	}
	sender := "Ledgerly Community <digest@ledgerly.example>"
	g.src.push(digest("41", g.now))
	g.step()
	g.now = g.now.Add(2 * time.Hour)
	if _, err := g.st.RecordPolicy(ctx, ab.ScopePersonal, memory.DismissPolicy(ab.KindGeneric, sender)); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(7 * 24 * time.Hour)
	g.src.push(digest("42", g.now))
	g.step()
	onToday := func(key string) bool {
		t.Helper()
		v, err := g.r.d.Topics.Today(ctx, ab.ScopePersonal, g.now)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range append(append([]ab.Topic{}, v.NeedsYou...), v.Moving...) {
			if x.Key == key {
				return true
			}
		}
		return false
	}
	if !onToday("digest:ledgerly-42") {
		t.Fatal("after one dismissal the next digest is not on Today: one dismissal teaches nothing yet")
	}
	rows := g.home.count()
	if _, err := g.st.RecordPolicy(ctx, ab.ScopePersonal, memory.DismissPolicy(ab.KindGeneric, sender)); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(7 * 24 * time.Hour)
	g.src.push(digest("43", g.now))
	g.step()
	if n := g.home.count(); n != rows || onToday("digest:ledgerly-43") {
		t.Fatalf("the third digest was shown: home rows %d → %d, on Today %v", rows, n, onToday("digest:ledgerly-43"))
	}
	third, err := g.st.LatestByKey(ctx, ab.ScopePersonal, "digest:ledgerly-43")
	if err != nil {
		t.Fatal(err)
	}
	if third.State.Open() {
		t.Fatalf("the third digest is %s, want folded", third.State)
	}
	posts, err := g.st.Posts(ctx, ab.ScopePersonal, third.ID, 0, 0)
	if err != nil || len(posts) != 0 {
		t.Fatalf("the quiet thread has posts %+v %v", posts, err)
	}
	// A sender you dismissed only once, or long ago, is not quiet.
	if memory.Quiet([]store.Policy{}, ab.KindGeneric, []string{sender}, g.now) {
		t.Fatal("quiet with no policy")
	}
}

func deckPromiseJSON() string {
	return `{"kind":"commitment","needs_you":false,"importance":2,"topic":{"key":"commit:deck","title":"Q1 partner deck","match":null},
"commitment":{"by":"me","to":"@nadia","what":"Q1 partner deck","due":"2026-11-27T17:00:00-05:00"},
"facts":[{"slot":"what","value":"Q1 partner deck","confidence":0.9}],
"next":{"step":"Send the deck","owner":"me","dueAt":"2026-11-27T17:00:00-05:00"},"confidence":0.9}`
}

func deckChaseJSON() string {
	return `{"kind":"commitment","needs_you":true,"importance":2,"topic":{"key":"commit:deck","title":"Q1 partner deck","match":"commit:deck"},
"facts":[{"slot":"status","value":"Nadia asked","confidence":0.9}],"question":"Send Nadia the deck today?","options":["Send today","Tell her Wednesday"],"confidence":0.9}`
}

// Recall: a later mail on a thread with your open promise names the promise
// and its due date.
func TestStepRecallsTheCommitmentAChaseConnectsTo(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	g.model.answers["Re: Q1 partner deck (sent)"] = deckPromiseJSON()
	g.model.answers["Did the deck go out"] = deckChaseJSON()
	g.src.push(mail("m-promise", "Re: Q1 partner deck (sent)", "I'll send the deck by Friday.", nil, g.now))
	g.step()
	cs, err := g.st.OpenCommitments(ctx, ab.ScopePersonal, store.CommitmentFilter{})
	if err != nil || len(cs) != 1 || cs[0].What != "Q1 partner deck" || cs[0].TopicID == "" {
		t.Fatalf("the promise is not in the commitments ledger: %+v %v", cs, err)
	}
	g.now = g.now.Add(14 * 24 * time.Hour)
	g.src.push(mail("m-chase", "Did the deck go out?", "We review on Wednesday.", nil, g.now))
	g.step()
	last := g.home.rows[len(g.home.rows)-1].LeadIn
	if !strings.Contains(last, "deck") || !strings.Contains(last, "27 Nov") {
		t.Fatalf("the chase's lead-in %q doesn't name the promise and its due date", last)
	}
}
