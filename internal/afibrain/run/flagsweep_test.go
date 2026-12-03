package run

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func permitJSON(match string) string {
	return `{"kind":"generic","needs_you":true,"importance":1,"topic":{"key":"form:permit","title":"Permit form","match":` + match + `},
"deadline":"2026-11-26T17:00:00-05:00","facts":[{"slot":"status","value":"form to sign","confidence":0.9}],
"question":"Sign the permit form by Thursday?","options":["Signed","Not this time"],"recommended":"Signed","confidence":0.9}`
}

// A later mail that asks the question you already answered brings no new
// need: the answered Ask carried it. When the deadline's day comes, the
// thread does not come back to Needs you.
func TestAReaskedQuestionsFlagIsSpentByItsAnswer(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	me := ab.ScopePersonal
	g.model.answers["Permit form due"] = permitJSON("null")
	g.model.answers["Reminder: permit form"] = permitJSON(`"form:permit"`)
	g.src.push(mail("m-permit-1", "Permit form due Thursday", "Please sign and return it by Thursday 5 PM.", nil, g.now))
	g.step()
	th, err := g.st.FindOpenByKey(ctx, me, "form:permit")
	if err != nil {
		t.Fatal(err)
	}
	asks, err := g.st.AsksOf(ctx, me, th.ID)
	if err != nil || len(asks) != 1 {
		t.Fatalf("asks %+v %v", asks, err)
	}
	g.now = g.now.Add(time.Hour)
	if _, err := g.st.AnswerAsk(ctx, me, asks[0].ID, "Signed"); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(2 * time.Hour)
	g.src.push(mail("m-permit-2", "Reminder: permit form due Thursday", "A reminder to sign and return the form by Thursday 5 PM.", nil, g.now))
	g.step()
	if asks, _ := g.st.AsksOf(ctx, me, th.ID); len(asks) != 1 {
		t.Fatalf("the reminder asked again: %d asks", len(asks))
	}

	g.now = time.Date(2026, 11, 26, 8, 0, 0, 0, toronto) // Thursday
	if _, err := g.r.d.Topics.Sweep(ctx, me, g.now); err != nil {
		t.Fatal(err)
	}
	got, err := g.st.GetTopic(ctx, me, th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State == ab.StateWaitingYou {
		t.Fatalf("the re-asked question's flag brought the answered thread back to waiting on you")
	}
}
