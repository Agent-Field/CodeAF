package brain_test

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// An answer that hands the step to one person ("Yes, ask @milo") makes the
// thread wait on them; a plain yes leaves the next step as it was.
func TestAnAnswerThatHandsTheStepOnWaitsOnThatPerson(t *testing.T) {
	w := newWorld(t)
	rfp := w.apply(t, topics.Update{Key: "rfp:northwind", Kind: ab.KindOpportunity, Title: "Northwind RFP", NeedsYou: true,
		Question: "Have @milo ask Rhea for the packet?", Options: []string{"Yes, ask @milo", "I'll reply"}, Recommended: "Yes, ask @milo"})
	v, err := w.b.Thread(ctx, personal, rfp.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "Yes, ask @milo"})
	if err != nil || got.Thread.State != string(ab.StateWaitingOthers) {
		t.Fatalf("answered %+v %v, want waiting on @milo", got.Thread, err)
	}
	th, err := w.st.GetTopic(ctx, personal, rfp.ID)
	if err != nil || th.Next.Owner != "@milo" || th.Next.Step != "Ask @milo" {
		t.Fatalf("next %+v %v", th.Next, err)
	}

	again := w.apply(t, topics.Update{Key: "rfp:kestrel", Kind: ab.KindOpportunity, Title: "Kestrel RFP", NeedsYou: true,
		Question: "Have @milo ask Rhea?", Options: []string{"Yes, ask @milo", "No"}, Recommended: "Yes, ask @milo"})
	v, err = w.b.Thread(ctx, personal, again.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "No, don't ask @milo"}); err != nil {
		t.Fatal(err)
	}
	if th, _ := w.st.GetTopic(ctx, personal, again.ID); th.Next.Owner == "@milo" {
		t.Fatalf("a no handed the step to @milo: %+v", th.Next)
	}
}
