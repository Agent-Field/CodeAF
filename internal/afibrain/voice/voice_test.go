package voice

import (
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func head(segs ...ab.Segment) ab.Item { return ab.Item{Kind: ab.ItemNew, TopicID: "t1", Head: segs} }

func rules(vs []Violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Rule)
	}
	return out
}

func has(vs []Violation, rule string) bool {
	for _, v := range vs {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

func words(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) }

var (
	t = ab.T
	r = ab.R
)

// Each rule has a failing and a passing example. Passing examples are clean:
// no rule fires at all.
func TestLintRules(t2 *testing.T) {
	moved := ab.Item{Kind: ab.ItemDelta, Slot: "return", From: "AC342", To: "UA902",
		Head: []ab.Segment{t("changed: return "), r(ab.RefFlight, "AC342"), t(" → "), r(ab.RefFlight, "UA902")}}
	cases := []struct {
		name string
		rule string // "" means the item is clean
		item ab.Item
		ctx  LintContext
	}{
		// V1 one line, ≤ 14 words, detail ≤ 40.
		{"V1 line break", "V1", head(t("Return moved\nto Friday")), LintContext{}},
		{"V1 fifteen words", "V1", head(t(words(15))), LintContext{}},
		{"V1 long detail", "V1", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return moved")}, Detail: []ab.Segment{t(words(41))}}, LintContext{}},
		{"V1 empty head", "V1", head(), LintContext{}},
		{"V1 fourteen words", "", head(t(words(14))), LintContext{}},
		{"V1 forty detail words", "", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return moved")}, Detail: []ab.Segment{t(words(40))}}, LintContext{}},
		// V2 banned phrases.
		{"V2 read receipt curly", "V2", head(t("Please let me know once you’ve read this")), LintContext{}},
		{"V2 read receipt straight", "V2", head(t("Refund filed, let me know when you've read it")), LintContext{}},
		{"V2 urgent", "V2", head(t("URGENT: gate changed")), LintContext{}},
		{"V2 feel free", "V2", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Gate changed")}, Detail: []ab.Segment{t("Feel free to ask")}}, LintContext{}},
		{"V2 clean", "", head(t("Gate changed")), LintContext{}},
		// V3 at most one hedge, naming what is unverified.
		{"V3 two hedges", "V3", head(t("Seat might possibly be confirmed")), LintContext{}},
		{"V3 bare hedge", "V3", head(t("Unverified")), LintContext{}},
		{"V3 hedge on a pronoun", "V3", head(t("Refund filed; it might")), LintContext{}},
		{"V3 seat unverified", "", head(t("Rebooked, seat unverified")), LintContext{}},
		{"V3 May is a month", "", head(t("Renewal due May 3")), LintContext{}},
		// V4 conclusion first.
		{"V4 hi", "V4", head(t("Hi Santosh, return moved")), LintContext{}},
		{"V4 just", "V4", head(t("Just a heads up on the return")), LintContext{}},
		{"V4 first person is fine", "", head(t("I’ve rebooked the return")), LintContext{}},
		{"V4 opinion is fine", "", head(t("I'd take the earlier return")), LintContext{}},
		{"V4 here's", "V4", head(t("Here's the return update")), LintContext{}},
		{"V4 so", "V4", head(t("So, the return moved")), LintContext{}},
		{"V4 subject first", "", head(t("Return rebooked")), LintContext{}},
		// V5 numbers and names as Refs.
		{"V5 money", "V5", head(t("Refund of $412.50 filed")), LintContext{}},
		{"V5 euro", "V5", head(t("Refund of €40 filed")), LintContext{}},
		{"V5 clock", "V5", head(t("Call moved to 2 PM")), LintContext{}},
		{"V5 flight", "V5", head(t("AC342 cancelled")), LintContext{}},
		{"V5 booking", "V5", head(t("Booking QX7RTP confirmed")), LintContext{}},
		{"V5 handle", "V5", head(t("Ask @lena for the deck")), LintContext{}},
		{"V5 refs", "", head(t("Refund of "), r(ab.RefMoney, "$412.50"), t(" from "), r(ab.RefHandle, "@lena"), t(" on "), r(ab.RefFlight, "AC342")), LintContext{}},
		// V6 deltas only state changed slots.
		{"V6 unchanged slot", "V6", moved, LintContext{Changed: map[string]bool{"outbound": true}}},
		{"V6 changed slot", "", moved, LintContext{Changed: map[string]bool{"return": true}}},
		// V7 no repeating a fact already shown.
		{"V7 repeat", "V7", head(t("Return on "), r(ab.RefFlight, "UA902")), LintContext{Shown: []string{"UA902"}}},
		{"V7 delta from side", "", moved, LintContext{Shown: []string{"AC342"}}},
		// V8 no superseded value but the from side of a delta.
		{"V8 superseded ref", "V8", head(t("Call at "), r(ab.RefTime, "2:30 PM")), LintContext{Superseded: []string{"2:30 PM"}}},
		{"V8 superseded flight", "V8", head(t("Return still "), r(ab.RefFlight, "AC342")), LintContext{Superseded: []string{"AC342"}}},
		{"V8 delta from side", "", moved, LintContext{Superseded: []string{"AC342"}}},
		// V9 links named by what they are.
		{"V9 here", "V9", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return rebooked")}, Links: []ab.Link{{Label: "here", Target: "mail:1"}}}, LintContext{}},
		{"V9 click here", "V9", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return rebooked")}, Links: []ab.Link{{Label: "Click here", Target: "mail:1"}}}, LintContext{}},
		{"V9 url", "V9", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return rebooked")}, Links: []ab.Link{{Label: "https://aircanada.com/b", Target: "https://aircanada.com/b"}}}, LintContext{}},
		{"V9 named", "", ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{t("Return rebooked")}, Links: []ab.Link{{Label: "Air Canada rebooking mail", Target: "mail:1"}}}, LintContext{}},
	}
	for _, tc := range cases {
		t2.Run(tc.name, func(t2 *testing.T) {
			vs := Lint(tc.item, tc.ctx)
			if tc.rule == "" {
				if len(vs) != 0 {
					t2.Fatalf("want clean, got %v", vs)
				}
				return
			}
			if !has(vs, tc.rule) {
				t2.Fatalf("want %s, got %v", tc.rule, rules(vs))
			}
		})
	}
}

// The Dot lines that started this all fail; Afi's rewrites pass.
func TestLintDotLinesFailAfiRewritesPass(t2 *testing.T) {
	paragraph := "Hi Santosh, I wanted to let you know that I looked into your Air Canada trip again this morning. " +
		"The return flight you were booked on was cancelled overnight, and the airline has offered a rebooking " +
		"on a United flight the same evening, which I think should work with your meetings. I also checked the refund " +
		"status for the cancelled segment, and it seems the refund is still pending with the airline, though I am not " +
		"completely sure how long it will take. Let me know if you want me to do anything else."
	if n := len(strings.Fields(paragraph)); n < 85 {
		t2.Fatalf("paragraph has %d words", n)
	}
	superseded := LintContext{Superseded: []string{"2:30 PM"}}
	dot := []struct {
		item ab.Item
		want string
	}{
		{head(t("Please let me know once you've read this.")), "V2"},
		{head(t(paragraph)), "V1"},
		{head(t("Dana's call is at 2:00 PM ET, replacing the 2:30 I gave you earlier")), "V8"},
		{head(t("Just checking in on the expense question")), "V2"},
	}
	for _, d := range dot {
		vs := Lint(d.item, superseded)
		if !has(vs, d.want) {
			t2.Errorf("%q: want %s, got %v", ab.Plain(d.item.Head), d.want, rules(vs))
		}
	}

	afi := []ab.Item{
		{Kind: ab.ItemDelta, Slot: "start_at", From: "2:30 PM", To: "2:00 PM ET",
			Head: []ab.Segment{t("changed: Dana's call "), r(ab.RefTime, "2:30 PM"), t(" → "), r(ab.RefTime, "2:00 PM ET")}},
		DeltaItem(ab.Topic{ID: "t1", Title: "Boston trip"}, "return", "AC342", "UA902"),
		FoldItem("Still open", 1),
		head(t("Expense: "), r(ab.RefMoney, "$84.20"), t(" at Blue Bottle, which card?")),
	}
	ctx := LintContext{Superseded: []string{"2:30 PM", "AC342"}}
	for _, it := range afi {
		if vs := Lint(it, ctx); len(vs) != 0 {
			t2.Errorf("%q: want clean, got %v", ab.Plain(it.Head), vs)
		}
	}
}

func TestLintReply(t2 *testing.T) {
	if vs := LintReply(words(121), nil, false); !has(vs, "V1") {
		t2.Errorf("121-word reply: got %v", vs)
	}
	if vs := LintReply(words(121), nil, true); len(vs) != 0 {
		t2.Errorf("asked for detail: got %v", vs)
	}
	if vs := LintReply("Hi! Your call is at 2:00 PM now, not 2:30.", []string{"2:30 PM"}, false); !has(vs, "V8") {
		t2.Errorf("superseded value in reply: got %v", vs)
	}
	// Chat stays natural: greetings and plain times are fine; the from side of a change is fine.
	if vs := LintReply("Hi! Moved it: 2:30 PM → 2:00 PM ET. Anything else?", []string{"2:30 PM"}, false); len(vs) != 0 {
		t2.Errorf("natural reply: got %v", vs)
	}
}

func TestWordsCountsARefAsOneWord(t2 *testing.T) {
	segs := []ab.Segment{t("changed: return "), r(ab.RefTime, "2:00 PM ET"), t(" → "), r(ab.RefFlight, "UA902")}
	if got := Words(segs); got != 4 {
		t2.Fatalf("Words = %d, want 4", got)
	}
}

func TestComposeHelpers(t2 *testing.T) {
	topic := ab.Topic{ID: "t1", Kind: ab.KindTravel, Title: "Boston trip", State: ab.StateActive,
		Status: []ab.Segment{t("return "), r(ab.RefFlight, "UA902"), t(" " + words(20))}}
	it := NewItem(topic)
	if it.Kind != ab.ItemNew || it.TopicID != "t1" || !strings.HasPrefix(ab.Plain(it.Head), "Boston trip: return UA902") {
		t2.Fatalf("NewItem = %+v", it)
	}
	if Words(it.Head) > 14 || len(Lint(it, LintContext{})) != 0 {
		t2.Fatalf("NewItem %q: %d words, %v", ab.Plain(it.Head), Words(it.Head), Lint(it, LintContext{}))
	}

	d := DeltaItem(topic, "return", "AC342", "UA902")
	if ab.Plain(d.Head) != "changed: return AC342 → UA902" || d.Kind != ab.ItemDelta || d.Slot != "return" || d.From != "AC342" || d.To != "UA902" {
		t2.Fatalf("DeltaItem = %+v", d)
	}
	if d.Head[1].Ref == nil || d.Head[1].Ref.Kind != ab.RefFlight {
		t2.Fatalf("from value should be a flight ref: %+v", d.Head)
	}
	d = DeltaItem(topic, "refund", "$0", "$412.50")
	if vs := Lint(d, LintContext{Superseded: []string{"$0"}}); len(vs) != 0 {
		t2.Fatalf("money delta: %v", vs)
	}
	d = DeltaItem(topic, "next_step", "draft", "review")
	if ab.Plain(d.Head) != "changed: next step draft → review" {
		t2.Fatalf("plain values stay text: %q", ab.Plain(d.Head))
	}

	f := FoldItem("Still open", 2)
	if ab.Plain(f.Head) != "Still open (2)" || f.Kind != ab.ItemFold {
		t2.Fatalf("FoldItem = %+v", f)
	}
}

func TestFallbackAlwaysPasses(t2 *testing.T) {
	kinds := []ab.Kind{ab.KindTravel, ab.KindMoneyOffer, ab.KindCommitment, ab.KindMeetingPrep,
		ab.KindExpense, ab.KindIncident, ab.KindOpportunity, ab.KindGeneric, "plugin_kind"}
	states := []ab.TopicState{ab.StateActive, ab.StateWaitingYou, ab.StateWaitingOthers, ab.StateScheduled,
		ab.StateResolved, ab.StateExpired, ab.StateDismissed, ""}
	titles := []string{"Boston trip", "", "AC342 to Boston", "Just checking in", "Hi there", words(30), "Line\nbreak", "might maybe possibly"}
	for _, k := range kinds {
		for _, s := range states {
			for _, title := range titles {
				it := Fallback(ab.Topic{ID: "t1", Kind: k, State: s, Title: title})
				if vs := Lint(it, LintContext{}); len(vs) != 0 || len(it.Head) == 0 || it.TopicID != "t1" {
					t2.Fatalf("Fallback(%s, %s, %q) = %q: %v", k, s, title, ab.Plain(it.Head), vs)
				}
			}
		}
	}
	if got := ab.Plain(Fallback(ab.Topic{Kind: ab.KindTravel, State: ab.StateWaitingYou, Title: "Boston trip"}).Head); got != "Boston trip: needs you" {
		t2.Fatalf("Fallback = %q", got)
	}
}
