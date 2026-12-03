package eval

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// The judge reads the screen the person sees: Today's rows with their fact,
// deadline and state, and the home chat's cards drawn from the live row
// under their lead-in. A card whose case has ended leaves the chat, a stub is
// not drawn, and a card that said "needs you" about a case that no longer
// does shows the case as it is now, without the stale lead-in.
func TestRenderViewDrawsWhatThePersonSees(t *testing.T) {
	seg := func(s string) []ab.Segment { return []ab.Segment{{Text: s}} }
	venue := wire.ThreadRow{ID: "t1", Title: "Venue contract", State: "waiting_you", Dot: "gold", DotWord: "needs you",
		Fact: seg("sign by Friday"), Deadline: &wire.Deadline{Label: "Fri 5 PM"}}
	kitchen := wire.ThreadRow{ID: "t2", Title: "Kitchen repair", State: "waiting_others", Dot: "blue", DotWord: "waiting on @lee",
		Fact: seg("quote sent"), Channel: &wire.Ref{ID: "c1", Name: "home"}}
	rsvp := wire.ThreadRow{ID: "t3", Title: "Book club RSVP", State: "resolved", Dot: "gray", DotWord: "for your info", Fact: seg("going")}
	cp := Checkpoint{
		Today: wire.Today{NeedsYou: []wire.ThreadRow{venue}, Moving: []wire.ThreadRow{kitchen}, Fyi: 2, FoldedToday: 1},
		Rows:  map[string]wire.ThreadRow{"t1": venue, "t2": kitchen, "t3": rsvp},
		Home: []wire.HomeItem{
			{Seq: 1, Type: wire.HomeThreadRow, Author: "afi", LeadIn: "Book club RSVP needs you:", ThreadID: "t3", Group: wire.GroupNeedsYou},
			{Seq: 2, Type: wire.HomeStub, Author: "afi", Text: "Venue contract · moved down", ThreadID: "t1"},
			{Seq: 3, Type: wire.HomeThreadRow, Author: "afi", LeadIn: "Kitchen repair needs you:", ThreadID: "t2", Group: wire.GroupNeedsYou},
			{Seq: 4, Type: wire.HomeMessage, Author: "me", Text: "what's new?"},
			{Seq: 5, Type: wire.HomeMessage, Author: "afi", Text: "Two things moved since this morning."},
			{Seq: 6, Type: wire.HomeThreadRow, Author: "afi", LeadIn: "Venue contract needs you:", ThreadID: "t1", Group: wire.GroupNeedsYou},
		},
		Proposed: []string{"money"},
	}
	want := `Needs you:
  - Venue contract — sign by Friday · Fri 5 PM · needs you
Moving:
  - Kitchen repair — quote sent (#home) · waiting on @lee
For your info: 2 folded
Folded today: 1
Latest in the chat:
  - Kitchen repair — quote sent (#home) · waiting on @lee
  - Two things moved since this morning.
  - Venue contract needs you: Venue contract — sign by Friday · Fri 5 PM · needs you
Channels proposed, waiting for your answer: #money
`
	if got := RenderView(cp); got != want {
		t.Fatalf("RenderView:\n%s\nwant:\n%s", got, want)
	}
}

// A card that said "needs you" speaks for the screen only while its case is
// in Needs you: once its question has aged into Still open, the card shows
// the case without the lead-in, so the chat never contradicts the lists.
func TestRenderViewDropsANeedsYouLeadInOnceTheCaseIsStillOpen(t *testing.T) {
	form := wire.ThreadRow{ID: "t1", Title: "Permission form", State: "waiting_you", Dot: wire.DotGold, DotWord: "needs you",
		Fact: []ab.Segment{{Text: "Sign and return?"}}}
	cp := Checkpoint{
		Today: wire.Today{StillOpen: []wire.ThreadRow{form}},
		Rows:  map[string]wire.ThreadRow{"t1": form},
		Home: []wire.HomeItem{{Seq: 1, Type: wire.HomeThreadRow, Author: "afi", LeadIn: "Permission form needs you:", ThreadID: "t1",
			Group: wire.GroupNeedsYou}},
	}
	want := `Needs you:
  (none)
Moving:
  (none)
Still open (1):
  - Permission form — Sign and return? · needs you
Latest in the chat:
  - Permission form — Sign and return? · needs you
`
	if got := RenderView(cp); got != want {
		t.Fatalf("RenderView:\n%s\nwant:\n%s", got, want)
	}
}

// The judge is blind to which side is Afi: a case Afi is working on reads as
// in progress, never by Afi's name.
func TestRenderViewNeverNamesTheAssistant(t *testing.T) {
	quote := wire.ThreadRow{ID: "t1", Title: "Kit quote", State: "active", Dot: wire.DotBlue, Working: true, DotWord: "Afi is working",
		Fact: []ab.Segment{{Text: "drafting the quote"}}}
	cp := Checkpoint{
		Today: wire.Today{Moving: []wire.ThreadRow{quote}},
		Rows:  map[string]wire.ThreadRow{"t1": quote},
		Home:  []wire.HomeItem{{Seq: 1, Type: wire.HomeThreadRow, Author: "afi", LeadIn: "Update on Kit quote:", ThreadID: "t1", Group: "moving"}},
	}
	want := `Needs you:
  (none)
Moving:
  - Kit quote — drafting the quote · in progress
Latest in the chat:
  - Update on Kit quote: Kit quote — drafting the quote · in progress
`
	if got := RenderView(cp); got != want {
		t.Fatalf("RenderView:\n%s\nwant:\n%s", got, want)
	}
}
