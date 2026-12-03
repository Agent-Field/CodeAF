package channels

import (
	"reflect"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

var now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func at(d time.Duration) *time.Time { x := now.Add(d); return &x }

func chans() []ChannelInfo {
	return []ChannelInfo{
		{ID: "c-travel", Name: "travel", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindTravel: 4}, RecentActors: []string{"aircanada.ca"}},
		{ID: "c-money", Name: "money", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindExpense: 3, ab.KindMoneyOffer: 1}, RecentActors: []string{"uber.com"}},
		{ID: "c-news", Name: "news", Origin: ab.OriginAgent, AgentJob: &ab.AgentJob{AutomationID: "auto-news"}, RecentKinds: map[ab.Kind]int{ab.KindGeneric: 5}},
	}
}

func TestPlaceJoinsTheChannelNamedForTheKindsArea(t *testing.T) {
	p := Place(ThreadInfo{Kind: ab.KindTravel, Title: "Boston trip"}, chans(), nil, "")
	if p.ChannelID != "c-travel" || p.Score < PlaceThreshold {
		t.Fatalf("Place = %+v, want c-travel at or above threshold", p)
	}
}

func TestPlaceTakesTriagesProposedArea(t *testing.T) {
	p := Place(ThreadInfo{Kind: ab.KindGeneric, Title: "Taxi receipt", Area: "money"}, chans(), nil, "")
	if p.ChannelID != "c-money" {
		t.Fatalf("Place by area = %+v, want c-money", p)
	}
	p = Place(ThreadInfo{Kind: ab.KindGeneric, Title: "Taxi receipt"}, chans(), nil, "#Money")
	if p.ChannelID != "c-money" {
		t.Fatalf("Place by proposed name = %+v, want c-money", p)
	}
}

func TestPlaceBelowThresholdStaysInTheHomeChatOnly(t *testing.T) {
	// Only a partial kind share and no actor overlap: 0.3·(1/4) < 0.5.
	cs := []ChannelInfo{{ID: "c-money", Name: "money", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindGeneric: 1, ab.KindExpense: 3}}}
	p := Place(ThreadInfo{Kind: ab.KindGeneric, Title: "Dentist"}, cs, nil, "health")
	if p.ChannelID != "" || p.Score >= PlaceThreshold {
		t.Fatalf("Place = %+v, want home chat only", p)
	}
	if Place(ThreadInfo{Kind: ab.KindTravel}, nil, nil, "travel").ChannelID != "" {
		t.Fatal("no channels: want home chat only")
	}
}

func TestPlaceRecentKindsAndActorsCanReachTheThreshold(t *testing.T) {
	cs := []ChannelInfo{{ID: "c-hiring", Name: "hiring", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindGeneric: 3}, RecentActors: []string{"@ana"}}}
	p := Place(ThreadInfo{Kind: ab.KindGeneric, Actors: []string{"@ana"}}, cs, nil, "")
	if p.ChannelID != "c-hiring" {
		t.Fatalf("full kind share + actor overlap = %+v, want c-hiring", p)
	}
	p = Place(ThreadInfo{Kind: ab.KindGeneric, Actors: []string{"@bo"}}, cs, nil, "")
	if p.ChannelID != "" {
		t.Fatalf("kind share alone = %+v, want home chat only", p)
	}
}

func TestPlaceALearnedMoveWins(t *testing.T) {
	moves := []LearnedMove{{Kind: ab.KindTravel, Actor: "concur@corp.com", ChannelID: "c-money"}}
	p := Place(ThreadInfo{Kind: ab.KindTravel, Actors: []string{"concur@corp.com"}}, chans(), moves, "travel")
	if p.ChannelID != "c-money" || p.Score != 1 {
		t.Fatalf("learned actor move = %+v, want c-money at 1", p)
	}
	moves = []LearnedMove{{Kind: ab.KindTravel, Domain: "corp.com", ChannelID: "c-money"}}
	p = Place(ThreadInfo{Kind: ab.KindTravel, Actors: []string{"Expenses@Corp.com"}}, chans(), moves, "travel")
	if p.ChannelID != "c-money" || p.Score != 1 {
		t.Fatalf("learned domain move = %+v, want c-money at 1", p)
	}
	// A move for another kind does not apply; neither does one to a channel that is gone.
	moves = []LearnedMove{{Kind: ab.KindExpense, Actor: "concur@corp.com", ChannelID: "c-money"}, {Kind: ab.KindTravel, Actor: "concur@corp.com", ChannelID: "c-gone"}}
	p = Place(ThreadInfo{Kind: ab.KindTravel, Actors: []string{"concur@corp.com"}}, chans(), moves, "")
	if p.ChannelID != "c-travel" {
		t.Fatalf("non-matching moves = %+v, want c-travel by rules", p)
	}
}

func TestPlaceAgentChannelsTakeOnlyTheirOwnRuns(t *testing.T) {
	p := Place(ThreadInfo{Kind: ab.KindGeneric, Area: "news"}, chans(), nil, "news")
	if p.ChannelID != "" {
		t.Fatalf("agent channel took an outside thread: %+v", p)
	}
	p = Place(ThreadInfo{Kind: ab.KindGeneric, Title: "AI news · Wed", FromAutomation: "auto-news"}, chans(), nil, "")
	if p.ChannelID != "c-news" || p.Score != 1 {
		t.Fatalf("own run = %+v, want c-news", p)
	}
	p = Place(ThreadInfo{Kind: ab.KindGeneric, FromAutomation: "auto-other", Area: "news"}, chans(), nil, "")
	if p.ChannelID != "" {
		t.Fatalf("another automation's run = %+v, want home chat only", p)
	}
}

func hiring(n int, age time.Duration) []UnplacedThread {
	var out []UnplacedThread
	for i := 0; i < n; i++ {
		out = append(out, UnplacedThread{ID: string(rune('a' + i)), Kind: ab.KindGeneric, Area: "hiring", At: now.Add(-age)})
	}
	return out
}

func TestEarnProposesTheAreaWithThreeThreads(t *testing.T) {
	un := append(hiring(3, days(2)), UnplacedThread{ID: "x", Kind: ab.KindGeneric, Area: "garden", At: now.Add(-days(1))})
	p := Earn(un, chans(), nil, nil, now)
	want := &Proposal{Name: "hiring", Area: "hiring", ThreadIDs: []string{"a", "b", "c"}}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("Earn = %+v, want %+v", p, want)
	}
}

func TestEarnFallsBackToTheKindsArea(t *testing.T) {
	un := []UnplacedThread{
		{ID: "1", Kind: ab.KindIncident, At: now.Add(-days(1))},
		{ID: "2", Kind: ab.KindIncident, At: now.Add(-days(2))},
		{ID: "3", Kind: ab.KindIncident, At: now.Add(-days(3))},
	}
	p := Earn(un, chans(), nil, nil, now)
	if p == nil || p.Name != "code" || len(p.ThreadIDs) != 3 {
		t.Fatalf("Earn by kind area = %+v, want #code", p)
	}
}

func TestEarnNeedsThreeThreadsInsideTheWindow(t *testing.T) {
	if p := Earn(hiring(2, days(1)), chans(), nil, nil, now); p != nil {
		t.Fatalf("2 threads: %+v", p)
	}
	un := append(hiring(2, days(1)), UnplacedThread{ID: "old", Kind: ab.KindGeneric, Area: "hiring", At: now.Add(-days(31))})
	if p := Earn(un, chans(), nil, nil, now); p != nil {
		t.Fatalf("third thread outside 30 days: %+v", p)
	}
}

func TestEarnPicksTheAreaWithTheMostThreads(t *testing.T) {
	un := hiring(3, days(1))
	for i := 0; i < 4; i++ {
		un = append(un, UnplacedThread{ID: "h" + string(rune('0'+i)), Kind: ab.KindGeneric, Area: "health", At: now.Add(-days(1))})
	}
	if p := Earn(un, chans(), nil, nil, now); p == nil || p.Name != "health" || len(p.ThreadIDs) != 4 {
		t.Fatalf("Earn = %+v, want #health with 4", p)
	}
}

func TestEarnRefusesInsideAWeekOfTheLastChannel(t *testing.T) {
	if p := Earn(hiring(3, days(1)), chans(), at(-days(6)), nil, now); p != nil {
		t.Fatalf("6 days after the last channel: %+v", p)
	}
	if p := Earn(hiring(3, days(1)), chans(), at(-days(8)), nil, now); p == nil {
		t.Fatal("8 days after the last channel: want a proposal")
	}
}

func TestEarnRefusesAtEightAutoChannels(t *testing.T) {
	var cs []ChannelInfo
	for i, n := range []string{"travel", "money", "customers", "code", "people", "home", "health", "legal"} {
		cs = append(cs, ChannelInfo{ID: "c" + string(rune('0'+i)), Name: n, Origin: ab.OriginAuto})
	}
	if p := Earn(hiring(3, days(1)), cs, nil, nil, now); p != nil {
		t.Fatalf("at 8 auto channels: %+v", p)
	}
	// Agent channels don't count toward the cap.
	cs[7].Origin = ab.OriginAgent
	if p := Earn(hiring(3, days(1)), cs, nil, nil, now); p == nil {
		t.Fatal("7 auto + 1 agent: want a proposal")
	}
}

func TestEarnRefusesADeclinedArea(t *testing.T) {
	if p := Earn(hiring(3, days(1)), chans(), nil, []string{"hiring"}, now); p != nil {
		t.Fatalf("declined area: %+v", p)
	}
}

func TestEarnWithATakenNamePlacesIntoTheExistingChannel(t *testing.T) {
	un := []UnplacedThread{
		{ID: "1", Kind: ab.KindGeneric, Area: "travel", At: now.Add(-days(1))},
		{ID: "2", Kind: ab.KindGeneric, Area: "Travel", At: now.Add(-days(1))},
		{ID: "3", Kind: ab.KindTravel, At: now.Add(-days(1))},
	}
	p := Earn(un, chans(), at(-days(1)), nil, now)
	if p == nil || p.Existing != "c-travel" || len(p.ThreadIDs) != 3 {
		t.Fatalf("taken name = %+v, want Existing c-travel with 3 threads", p)
	}
}

func TestEarnNeverNamesAChannelOffTheArea(t *testing.T) {
	un := []UnplacedThread{
		{ID: "1", Kind: ab.KindGeneric, Area: "q4 2026", At: now.Add(-days(1))},
		{ID: "2", Kind: ab.KindGeneric, Area: "q4 2026", At: now.Add(-days(1))},
		{ID: "3", Kind: ab.KindGeneric, Area: "q4 2026", At: now.Add(-days(1))},
	}
	if p := Earn(un, chans(), nil, nil, now); p != nil {
		t.Fatalf("an area that is no channel name: %+v", p)
	}
}

func TestMergesProposesOverlappingAutoChannels(t *testing.T) {
	cs := []ChannelInfo{
		{ID: "c-money", Name: "money", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindMoneyOffer: 3, ab.KindExpense: 3}, RecentActors: []string{"stripe.com", "uber.com"}},
		{ID: "c-deals", Name: "deals", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindMoneyOffer: 2}, RecentActors: []string{"stripe.com", "uber.com"}},
		{ID: "c-code", Name: "code", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindIncident: 4}, RecentActors: []string{"github.com"}},
	}
	got := Merges(cs)
	if len(got) != 1 || got[0].From != "c-deals" || got[0].Into != "c-money" || got[0].Overlap < 0.6 {
		t.Fatalf("Merges = %+v, want deals into money", got)
	}
}

func TestMergesAtMostOnePerChannelAndNeverAgentChannels(t *testing.T) {
	same := func(id, name, origin string) ChannelInfo {
		return ChannelInfo{ID: id, Name: name, Origin: origin, RecentKinds: map[ab.Kind]int{ab.KindGeneric: 2}, RecentActors: []string{"@ana"}}
	}
	cs := []ChannelInfo{same("c1", "people", ab.OriginAuto), same("c2", "team", ab.OriginAuto), same("c3", "staff", ab.OriginAuto), same("c4", "news", ab.OriginAgent)}
	got := Merges(cs)
	seen := map[string]bool{}
	for _, m := range got {
		if m.From == "c4" || m.Into == "c4" {
			t.Fatalf("merge touched an agent channel: %+v", got)
		}
		if seen[m.From] || seen[m.Into] {
			t.Fatalf("channel in two proposals: %+v", got)
		}
		seen[m.From], seen[m.Into] = true, true
	}
	if len(got) != 1 {
		t.Fatalf("Merges = %+v, want exactly one pair among c1..c3", got)
	}
}

func TestMergesBelowOverlapProposesNothing(t *testing.T) {
	cs := []ChannelInfo{
		{ID: "a", Name: "travel", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindTravel: 3}, RecentActors: []string{"aircanada.ca"}},
		{ID: "b", Name: "money", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindTravel: 1, ab.KindExpense: 3}, RecentActors: []string{"uber.com"}},
	}
	if got := Merges(cs); len(got) != 0 {
		t.Fatalf("Merges = %+v, want none", got)
	}
}

func TestQuietFold(t *testing.T) {
	rows := []ChannelRowInput{
		{ID: "fresh", LastPostAt: at(-days(2))},
		{ID: "old", LastPostAt: at(-days(31))},
		{ID: "old-needs-you", LastPostAt: at(-days(40)), NeedsYou: 1},
		{ID: "new-empty", CreatedAt: now.Add(-days(1))},
		{ID: "old-empty", CreatedAt: now.Add(-days(45))},
	}
	visible, quiet := QuietFold(rows, now)
	if !reflect.DeepEqual(visible, []string{"fresh", "old-needs-you", "new-empty"}) || !reflect.DeepEqual(quiet, []string{"old", "old-empty"}) {
		t.Fatalf("QuietFold = %v / %v", visible, quiet)
	}
}

// A channel keeps the area it was earned for when you rename it: #events
// renamed #calendar still takes the meetings, by placement and by earning.
func TestARenamedChannelKeepsItsArea(t *testing.T) {
	cs := []ChannelInfo{{ID: "c-cal", Name: "calendar", Area: "events", Origin: ab.OriginAuto, NamedByYou: true}}
	p := Place(ThreadInfo{Kind: ab.KindMeetingPrep, Area: "events"}, cs, nil, "")
	if p.ChannelID != "c-cal" {
		t.Fatalf("a meeting after the rename: %+v", p)
	}
	un := []UnplacedThread{{ID: "m1", Kind: ab.KindMeetingPrep, Area: "events", At: now.Add(-days(1))}}
	if e := Earn(un, cs, at(-days(1)), nil, now); e == nil || e.Existing != "c-cal" || len(e.ThreadIDs) != 1 {
		t.Fatalf("an unplaced meeting is not moved into its area's channel: %+v", e)
	}
}

// An area that already has its channel takes every unplaced thread of the
// area, however few: the three-thread rule is for opening a new channel.
func TestAnExistingAreaChannelTakesAnyUnplacedThread(t *testing.T) {
	un := []UnplacedThread{{ID: "t1", Kind: ab.KindTravel, At: now.Add(-days(1))}}
	if e := Earn(un, chans(), at(-days(1)), nil, now); e == nil || e.Existing != "c-travel" || len(e.ThreadIDs) != 1 {
		t.Fatalf("a late trip is not moved into #travel: %+v", e)
	}
}
