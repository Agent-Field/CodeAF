package home

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
)

// Wednesday 2 Dec 2026, 10:00 in a fixed Eastern zone.
var (
	et  = time.FixedZone("ET", -5*3600)
	now = time.Date(2026, 12, 2, 10, 0, 0, 0, et)
)

func at(d time.Duration) *time.Time { x := now.Add(d); return &x }

func cur(slot, v string) ab.Fact { return ab.Fact{Slot: slot, Value: v} }

func old(slot, v string) ab.Fact {
	x := now.Add(-time.Hour)
	return ab.Fact{Slot: slot, Value: v, InvalidAt: &x, SupersededBy: "f-new"}
}

func topic(state ab.TopicState) ab.Topic {
	return ab.Topic{ID: "t1", Kind: ab.KindGeneric, Title: "Boston trip", State: state}
}

func TestDotEveryCase(t *testing.T) {
	cases := []struct {
		name    string
		t       ab.Topic
		working bool
		ask     *time.Time
		dot     string
		word    string
	}{
		{"needs you, due in 2h", withDeadline(topic(ab.StateWaitingYou), at(2*time.Hour)), false, nil, DotRed, "urgent"},
		{"needs you, due in 90m while working", withDeadline(topic(ab.StateWaitingYou), at(90*time.Minute)), true, nil, DotRed, "urgent"},
		{"needs you, due in 3h", withDeadline(topic(ab.StateWaitingYou), at(3*time.Hour)), false, nil, DotGold, "needs you"},
		{"needs you, due in 2h01m", withDeadline(topic(ab.StateWaitingYou), at(2*time.Hour+time.Minute)), false, nil, DotGold, "needs you"},
		// A passed deadline is gold, never red, however long its Ask has been open (AFI-ARCHITECTURE §14.6).
		{"ask open 4 days, deadline passed", withDeadline(topic(ab.StateWaitingYou), at(-time.Hour)), false, at(-96 * time.Hour), DotGold, "needs you"},
		{"ask open 2 days, deadline passed", withDeadline(topic(ab.StateWaitingYou), at(-time.Hour)), false, at(-48 * time.Hour), DotGold, "needs you"},
		{"ask open 4 days, no deadline", topic(ab.StateWaitingYou), false, at(-96 * time.Hour), DotGold, "needs you"},
		{"needs you", topic(ab.StateWaitingYou), false, nil, DotGold, "needs you"},
		{"waiting you while working", topic(ab.StateWaitingYou), true, nil, DotGold, "needs you"},
		{"active, working", topic(ab.StateActive), true, nil, DotWorking, "Afi is working"},
		{"waiting others, working", topic(ab.StateWaitingOthers), true, nil, DotWorking, "Afi is working"},
		{"waiting on a handle", withOwner(topic(ab.StateWaitingOthers), "@rhea"), false, nil, DotBlue, "waiting on @rhea"},
		{"waiting on a bare handle", withOwner(topic(ab.StateWaitingOthers), "rhea"), false, nil, DotBlue, "waiting on @rhea"},
		{"waiting, no handle", topic(ab.StateWaitingOthers), false, nil, DotBlue, "waiting on others"},
		{"waiting, owner afi", withOwner(topic(ab.StateWaitingOthers), ab.OwnerAfi), false, nil, DotBlue, "waiting on others"},
		{"scheduled", withOwner(topic(ab.StateScheduled), "@aircanada"), false, nil, DotBlue, "waiting on @aircanada"},
		{"active, idle", topic(ab.StateActive), false, nil, DotGray, "for your info"},
		{"resolved", topic(ab.StateResolved), false, nil, DotGray, "for your info"},
		{"resolved while working", topic(ab.StateResolved), true, nil, DotGray, "for your info"},
		{"expired, deadline near", withDeadline(topic(ab.StateExpired), at(time.Hour)), false, nil, DotGray, "for your info"},
		{"dismissed", topic(ab.StateDismissed), false, nil, DotGray, "for your info"},
	}
	for _, c := range cases {
		dot, word := Dot(c.t, c.working, now)
		if dot != c.dot || word != c.word {
			t.Errorf("%s: got %s %q, want %s %q", c.name, dot, word, c.dot, c.word)
		}
	}
	if dot, _ := Dot(withDeadline(topic(ab.StateWaitingYou), at(time.Hour)), false, now); dot != DotRed {
		t.Errorf("Dot without ask time: got %s, want red", dot)
	}
}

func withDeadline(t ab.Topic, d *time.Time) ab.Topic { t.DeadlineAt = d; return t }
func withOwner(t ab.Topic, o string) ab.Topic        { t.Next.Owner = o; return t }

func TestDeskGroupEveryCase(t *testing.T) {
	cases := []struct {
		state   ab.TopicState
		working bool
		want    string
	}{
		{ab.StateWaitingYou, false, GroupNeedsYou},
		{ab.StateWaitingYou, true, GroupNeedsYou},
		{ab.StateActive, true, GroupRunning},
		{ab.StateWaitingOthers, true, GroupRunning},
		{ab.StateActive, false, GroupWaiting},
		{ab.StateWaitingOthers, false, GroupWaiting},
		{ab.StateScheduled, false, GroupWaiting},
		{ab.StateResolved, false, GroupDone},
		{ab.StateExpired, true, GroupDone},
		{ab.StateDismissed, false, GroupDone},
	}
	for _, c := range cases {
		if got := DeskGroup(topic(c.state), c.working); got != c.want {
			t.Errorf("DeskGroup(%s, working=%v) = %s, want %s", c.state, c.working, got, c.want)
		}
	}
}

func TestFactPrefersTheOpenAsk(t *testing.T) {
	tp := ab.Topic{Kind: ab.KindExpense, Facts: []ab.Fact{cur("merchant", "Uber")}, Next: ab.Next{Step: "classify it"}}
	q := []ab.Segment{ab.R(ab.RefMoney, "C$23.40"), ab.T(" on the Brightpath card. Business or personal?")}
	if got := FactWithAsk(tp, q); !reflect.DeepEqual(got, q) {
		t.Fatalf("FactWithAsk = %q, want the ask's question", ab.Plain(got))
	}
}

func TestFactIsTheFirstCurrentSlotInKindOrder(t *testing.T) {
	tp := ab.Topic{Kind: ab.KindTravel, Facts: []ab.Fact{
		cur("refund", "C$640.28 to the card"), old("outbound", "AC716"), cur("outbound", "AC342 at 4:20 pm"),
	}, Next: ab.Next{Step: "rebook"}}
	got := Fact(tp)
	if ab.Plain(got) != "AC342 at 4:20 pm" {
		t.Fatalf("Fact = %q, want the current outbound", ab.Plain(got))
	}
	if got[0].Ref == nil || got[0].Ref.Kind != ab.RefFlight {
		t.Fatalf("flight should be a Ref: %+v", got)
	}
	if last := got[len(got)-1]; last.Ref == nil || last.Ref.Kind != ab.RefTime || last.Ref.Value != "4:20 pm" {
		t.Fatalf("time should be one Ref: %+v", got)
	}
	money := Fact(ab.Topic{Kind: ab.KindTravel, Facts: []ab.Fact{cur("refund", "C$640.28 to the card")}})
	if money[0].Ref == nil || money[0].Ref.Kind != ab.RefMoney || money[0].Ref.Value != "C$640.28" {
		t.Fatalf("money should be a Ref: %+v", money)
	}
}

func TestFactFallsBackToTheNextStep(t *testing.T) {
	tp := ab.Topic{Kind: ab.KindOpportunity, Facts: []ab.Fact{old("status", "packet sent")}, Next: ab.Next{Step: "Waiting on Rhea Lindqvist. Afi checks Thursday."}}
	if got := ab.Plain(Fact(tp)); got != "Waiting on Rhea Lindqvist. Afi checks Thursday." {
		t.Fatalf("Fact = %q, want the next step", got)
	}
}

func TestDeadlineLabel(t *testing.T) {
	if DeadlineLabel(topic(ab.StateWaitingYou), now, et) != nil {
		t.Fatal("no deadline: want nil")
	}
	cases := []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 2, 16, 20, 0, 0, et), "by 4:20 pm"},
		{time.Date(2026, 12, 2, 21, 20, 0, 0, time.UTC), "by 4:20 pm"}, // same instant in UTC
		{time.Date(2026, 12, 3, 9, 0, 0, 0, et), "Thu"},
		{time.Date(2026, 12, 8, 9, 0, 0, 0, et), "Tue"},
		{time.Date(2026, 12, 9, 9, 0, 0, 0, et), "Dec 9"},
		{time.Date(2026, 11, 30, 9, 0, 0, 0, et), "Nov 30"},
		{time.Date(2026, 12, 1, 18, 0, 0, 0, et), "Dec 1"}, // yesterday is a date, not "by"
	}
	for _, c := range cases {
		x := c.at
		d := DeadlineLabel(withDeadline(topic(ab.StateWaitingYou), &x), now, et)
		if d == nil || d.Label != c.want || !d.At.Equal(c.at) {
			t.Errorf("DeadlineLabel(%s) = %+v, want %q", c.at, d, c.want)
		}
	}
}

func TestGroup(t *testing.T) {
	rows := []RowInput{
		{ID: "gold-late", Dot: DotGold, DeadlineAt: at(48 * time.Hour)},
		{ID: "blue", Dot: DotBlue},
		{ID: "gold-none", Dot: DotGold},
		{ID: "gray-seen", Dot: DotGray},
		{ID: "red", Dot: DotRed, DeadlineAt: at(time.Hour)},
		{ID: "working", Dot: DotWorking},
		{ID: "gray-changed", Dot: DotGray, Changed: true},
		{ID: "gold-soon", Dot: DotGold, DeadlineAt: at(5 * time.Hour)},
		{ID: "gray-seen-2", Dot: DotGray},
	}
	needs, moving, fyi := Group(rows)
	if want := []string{"red", "gold-soon", "gold-late", "gold-none"}; !reflect.DeepEqual(needs, want) {
		t.Errorf("needs you = %v, want %v", needs, want)
	}
	if want := []string{"blue", "working", "gray-changed"}; !reflect.DeepEqual(moving, want) {
		t.Errorf("moving = %v, want %v", moving, want)
	}
	if fyi != 2 {
		t.Errorf("fyi = %d, want 2", fyi)
	}
}

func TestEntersTruthTable(t *testing.T) {
	verdicts := []ab.Outcome{ab.OutcomeAct, ab.OutcomeAsk, ab.OutcomeTell, ab.OutcomeSkip, ab.OutcomePing, ab.OutcomePingAsk}
	for _, v := range verdicts {
		for _, needs := range []bool{false, true} {
			for _, crit := range []bool{false, true} {
				for _, discussed := range []bool{false, true} {
					for _, imp := range []ab.Importance{ab.ImportanceHigh, ab.ImportanceCritical} {
						tp := topic(ab.StateActive)
						tp.Importance = imp
						want := v != ab.OutcomeSkip && (needs || discussed || (imp == ab.ImportanceCritical && crit))
						got := Enters(Change{NeedsYouNow: needs, TimeCritical: crit}, tp, discussed, v)
						if got != want {
							t.Errorf("Enters(needs=%v crit=%v discussed=%v imp=%d verdict=%s) = %v, want %v", needs, crit, discussed, imp, v, got, want)
						}
					}
				}
			}
		}
	}
}

func TestReanchor(t *testing.T) {
	if p := Reanchor(nil, "t1"); p != (Plan{NewRow: true}) {
		t.Errorf("no live row: %+v, want a new row and no stub", p)
	}
	if p := Reanchor(&LiveCard{ThreadID: "t1", Seq: 41}, "t1"); p != (Plan{StubSeq: 41, NewRow: true}) {
		t.Errorf("live row at 41: %+v, want stub 41 and a new row", p)
	}
	if p := Reanchor(&LiveCard{ThreadID: "t2", Seq: 41}, "t1"); p != (Plan{NewRow: true}) {
		t.Errorf("another thread's live row: %+v, want no stub", p)
	}
}

func TestLeadIn(t *testing.T) {
	tp := topic(ab.StateActive)
	if got := LeadIn(tp, Change{}); got != "Update on Boston trip:" {
		t.Errorf("LeadIn = %q", got)
	}
	if got := LeadIn(tp, Change{NeedsYouNow: true}); got != "Boston trip needs you:" {
		t.Errorf("LeadIn needs you = %q", got)
	}
	if got := LeadIn(ab.Topic{Kind: ab.KindTravel, Title: "évora trip"}, Change{NeedsYouNow: true}); got != "évora trip needs you:" {
		t.Errorf("LeadIn keeps the title as written: %q", got)
	}
	if got := LeadIn(ab.Topic{Kind: ab.KindTravel}, Change{NeedsYouNow: true}); got != "The trip needs you:" {
		t.Errorf("LeadIn without a title = %q", got)
	}
	// A title that repeats a superseded value is never spoken.
	tp = ab.Topic{Kind: ab.KindTravel, Title: "Call at 2:30 PM", Facts: []ab.Fact{old("outbound", "2:30 PM"), cur("outbound", "2:00 PM")}}
	got := LeadIn(tp, Change{})
	if got != "Update on the trip:" {
		t.Errorf("LeadIn with a stale title = %q", got)
	}
	for _, title := range []string{"", "Line\nbreak trip", strings.Repeat("word ", 40)} {
		tp := ab.Topic{Kind: ab.KindExpense, Title: title}
		if l := LeadIn(tp, Change{}); len(voice.LintReply(l, nil, false)) != 0 || strings.ContainsAny(l, "\r\n") || l == "" {
			t.Errorf("LeadIn(%q) = %q fails the reply lint", title, l)
		}
	}
}

func TestRundownExactLine(t *testing.T) {
	rows := []RowInput{
		{ID: "1", Title: "Boston trip", Dot: DotRed},
		{ID: "2", Title: "Uber expense", Dot: DotGold},
		{ID: "3", Title: "Northwind RFP", Dot: DotBlue},
		{ID: "4", Title: "Hall 4 talk", Dot: DotGray},
		{ID: "5", Title: "4 receipts filed", Dot: DotGray},
		{ID: "6", Title: "AI news", Dot: DotGray},
	}
	want := "2 need you: Boston trip, Uber expense. 1 moving: Northwind RFP. 3 for your info."
	if got := Rundown(rows); got != want {
		t.Fatalf("Rundown = %q, want %q", got, want)
	}
	if got := Rundown(nil); got != "Nothing new." {
		t.Fatalf("empty Rundown = %q", got)
	}
	if got := Rundown(rows[1:2]); got != "1 needs you: Uber expense." {
		t.Fatalf("one row Rundown = %q", got)
	}
}

func TestRundownStaysShort(t *testing.T) {
	var rows []RowInput
	for i := 0; i < 12; i++ {
		rows = append(rows, RowInput{ID: fmt.Sprint(i), Title: "Six words in this long title", Dot: []string{DotGold, DotBlue}[i%2]})
	}
	got := Rundown(rows)
	if n := len(strings.Fields(got)); n > 60 {
		t.Fatalf("Rundown has %d words: %q", n, got)
	}
	if !strings.Contains(got, "6 need you:") || !strings.Contains(got, "and 3 more") {
		t.Fatalf("Rundown = %q, want counts with the overflow named as a count", got)
	}
}

// The Dot-week, day 3: the Uber expense is still open, the RFP waits on
// Rhea, the Air Canada refund waits on the airline, receipts are filed.
func TestRundownDotWeekDay3PassesTheReplyLint(t *testing.T) {
	topics := []ab.Topic{
		{ID: "ubr", Kind: ab.KindExpense, Title: "Uber expense", State: ab.StateWaitingYou, NeedsYou: 1,
			Facts: []ab.Fact{cur("merchant", "Uber"), cur("amount", "C$23.40")}},
		{ID: "rfp", Kind: ab.KindOpportunity, Title: "Northwind RFP", State: ab.StateWaitingOthers,
			Next:  ab.Next{Step: "Afi checks Thursday", Owner: "@rhea"},
			Facts: []ab.Fact{old("status", "packet due Monday"), cur("status", "Rhea wants to connect")}, FactRev: 3, ShownRev: 2},
		{ID: "ref", Kind: ab.KindTravel, Title: "Air Canada refund", State: ab.StateWaitingOthers,
			Next:  ab.Next{Owner: "@aircanada"},
			Facts: []ab.Fact{old("refund", "C$412.50"), cur("refund", "C$640.28")}, FactRev: 2, ShownRev: 2},
		{ID: "rcp", Kind: ab.KindExpense, Title: "4 receipts filed", State: ab.StateResolved, FactRev: 1, ShownRev: 1},
		{ID: "tlk", Kind: ab.KindMeetingPrep, Title: "Hall 4 talk", State: ab.StateScheduled,
			Facts: []ab.Fact{old("start_at", "2:30 PM"), cur("start_at", "2:00 PM")}, FactRev: 2, ShownRev: 2},
	}
	var rows []RowInput
	var superseded []string
	for _, tp := range topics {
		r := NewRow(tp, false, now)
		rows = append(rows, r)
		superseded = append(superseded, r.Superseded...)
	}
	if len(superseded) != 3 {
		t.Fatalf("NewRow superseded = %v, want the 3 old values", superseded)
	}
	got := Rundown(rows)
	want := "1 needs you: Uber expense. 3 moving: Northwind RFP, Air Canada refund, Hall 4 talk. 1 for your info."
	if got != want {
		t.Fatalf("Rundown = %q, want %q", got, want)
	}
	if vs := voice.LintReply(got, superseded, false); len(vs) != 0 {
		t.Fatalf("Rundown fails LintReply: %v", vs)
	}
	if n := len(strings.Fields(got)); n > 60 {
		t.Fatalf("Rundown has %d words", n)
	}
}

func TestRundownNeverSpeaksASupersededTitle(t *testing.T) {
	rows := []RowInput{
		{ID: "1", Title: "Call at 2:30 PM", Dot: DotGold, Superseded: []string{"2:30 PM"}},
		{ID: "2", Title: "Uber expense", Dot: DotGold},
	}
	got := Rundown(rows)
	if vs := voice.LintReply(got, []string{"2:30 PM"}, false); len(vs) != 0 {
		t.Fatalf("Rundown = %q: %v", got, vs)
	}
	if got != "2 need you: Uber expense and 1 more." {
		t.Fatalf("Rundown = %q", got)
	}
	if got := Rundown(rows[:1]); got != "1 needs you." {
		t.Fatalf("only an unspeakable title: Rundown = %q, want the count alone", got)
	}
}

// Your own flight, still to come, reads as scheduled, not as waiting on others.
func TestDotOfYourScheduledStep(t *testing.T) {
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	due := now.Add(48 * time.Hour)
	th := ab.Topic{State: ab.StateScheduled, Next: ab.Next{Step: "Fly", Owner: ab.OwnerMe, DueAt: &due}}
	if dot, word := Dot(th, false, now); dot != DotBlue || word != "scheduled" {
		t.Fatalf("dot %s %q, want blue scheduled", dot, word)
	}
}
