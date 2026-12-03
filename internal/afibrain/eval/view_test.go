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
