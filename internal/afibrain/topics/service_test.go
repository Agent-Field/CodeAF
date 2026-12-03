package topics

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

type rig struct {
	t   *testing.T
	st  *store.Store
	svc *Service
	now time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{t: t, st: st, now: t0}
	st.SetClock(func() time.Time { return r.now })
	r.svc = New(st)
	return r
}

func (r *rig) advance(d time.Duration) { r.now = r.now.Add(d) }

func (r *rig) apply(scope ab.Scope, u Update) Applied {
	r.t.Helper()
	a, err := r.svc.Apply(context.Background(), scope, u)
	if err != nil {
		r.t.Fatalf("apply %s: %v", u.Key, err)
	}
	return a
}

func ids(ts []ab.Topic) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

func has(list []string, id string) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

// The Dot week: one trip disruption, a meeting time change, an expense
// question nobody answers and an offer that ends.
func TestDotWeek(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal

	// Sat: Air Canada cancels the return.
	arr := t0.Add(72 * time.Hour)
	trip := r.apply(me, Update{Key: "booking:QX7J2P", Kind: ab.KindTravel, Title: "Boston trip", SignalID: "sig_cancel",
		Facts: []store.FactInput{{Slot: "status", Value: "return cancelled"}, {Slot: "return", Value: "AC342", ValidTo: &arr}},
		Next:  ab.Next{Step: "rebook", Owner: ab.OwnerAfi}, Links: []ab.Link{{Label: "Air Canada cancellation mail", Target: "gmail:m1"}}})
	if !trip.Created || trip.Topic.State != ab.StateActive || trip.Topic.ExpiresAt == nil {
		t.Fatalf("trip not created: %+v", trip)
	}

	// Rebooked: UA902 supersedes AC342 in the return slot.
	r.advance(2 * time.Hour)
	arr2 := t0.Add(80 * time.Hour)
	reb := r.apply(me, Update{Key: "booking:QX7J2P", Kind: ab.KindTravel, SignalID: "sig_rebook",
		Facts: []store.FactInput{{Slot: "status", Value: "rebooked"}, {Slot: "return", Value: "UA902", ValidTo: &arr2}}})
	if reb.Created || reb.Topic.ID != trip.Topic.ID {
		t.Fatalf("rebook made a second topic")
	}
	if !hasChange(reb.Changes, Change{Slot: "return", From: "AC342", To: "UA902"}) {
		t.Fatalf("changes %+v", reb.Changes)
	}
	if f, _ := reb.Topic.CurrentFact("return"); f.Value != "UA902" {
		t.Fatalf("current return %q", f.Value)
	}
	if want := arr2.Add(24 * time.Hour); reb.Topic.ExpiresAt == nil || !reb.Topic.ExpiresAt.Equal(want) {
		t.Fatalf("trip expiry %v, want %v", reb.Topic.ExpiresAt, want)
	}
	hist, _ := r.st.FactHistory(ctx, me, trip.Topic.ID)
	if !hasSuperseded(hist, "return", "AC342") {
		t.Fatalf("AC342 not in history: %+v", hist)
	}

	// Dana moves the call 2:30 → 2:00.
	call := r.apply(me, Update{Key: "event:dana-call", Kind: ab.KindMeetingPrep, Title: "Dana call",
		Facts: []store.FactInput{{Slot: "start_at", Value: "2:30 PM ET"}}})
	moved := r.apply(me, Update{MatchID: call.Topic.ID, Key: "mail:thread-9", Kind: ab.KindMeetingPrep,
		Facts: []store.FactInput{{Slot: "start_at", Value: "2:00 PM ET"}}})
	if moved.Topic.ID != call.Topic.ID || !hasChange(moved.Changes, Change{Slot: "start_at", From: "2:30 PM ET", To: "2:00 PM ET"}) {
		t.Fatalf("dana change %+v", moved)
	}
	if ab.Plain(moved.Topic.Status) == "" || strings.Contains(ab.Plain(moved.Topic.Status), "2:30") {
		t.Fatalf("status repeats a superseded value: %q", ab.Plain(moved.Topic.Status))
	}

	// The expense question opens an Ask that nobody answers.
	exp := r.apply(me, Update{Key: "expense:uber-84", Kind: ab.KindExpense, Title: "Uber $84",
		Facts:    []store.FactInput{{Slot: "merchant", Value: "Uber"}, {Slot: "amount", Value: "$84"}},
		NeedsYou: true, Question: "Business or personal?", Options: []string{"Business", "Personal"}, Recommended: "Business",
		Deadline: at(5 * 24 * time.Hour)})
	if exp.AskOpened == nil || exp.Topic.State != ab.StateWaitingYou || exp.Topic.NeedsYou != 1 {
		t.Fatalf("expense ask %+v", exp)
	}
	again := r.apply(me, Update{Key: "expense:uber-84", Kind: ab.KindExpense, NeedsYou: true, Question: "Business or personal?"})
	if again.AskOpened != nil || again.Topic.NeedsYou != 1 {
		t.Fatal("the same question was asked twice")
	}
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || !has(ids(today.NeedsYou), exp.Topic.ID) || len(today.StillOpen) != 0 {
		t.Fatalf("fresh ask not in Needs you: %+v %v", today, err)
	}
	if err := r.st.RecordShown(ctx, me, exp.AskOpened.ID); err != nil {
		t.Fatal(err)
	}

	r.advance(25 * time.Hour)
	ask, _ := r.st.GetAsk(ctx, me, exp.AskOpened.ID)
	if !StillOpen(ask, r.now) {
		t.Fatal("ask not still open after 25h")
	}
	today, _ = r.svc.Today(ctx, me, r.now)
	if has(ids(today.NeedsYou), exp.Topic.ID) || len(today.StillOpen) != 1 || today.StillOpen[0].Ask.ID != ask.ID || today.StillOpen[0].TopicTitle != "Uber $84" {
		t.Fatalf("aged ask must fold into Still open: needs %v still %+v", ids(today.NeedsYou), today.StillOpen)
	}
	sw, err := r.svc.Sweep(ctx, me, r.now)
	if err != nil || !has(sw.Aged, ask.ID) {
		t.Fatalf("sweep aged %+v %v", sw, err)
	}
	if sw2, _ := r.svc.Sweep(ctx, me, r.now); has(sw2.Aged, ask.ID) {
		t.Fatal("aged reported twice")
	}

	// It resurfaces once, at the brief less than a day before its deadline.
	expTopic, _ := r.st.GetTopic(ctx, me, exp.Topic.ID)
	brief := t0.Add(5*24*time.Hour - 10*time.Hour)
	if !ShouldResurface(ask, expTopic, r.now, brief) {
		t.Fatal("should resurface at the brief before the deadline")
	}
	if err := r.st.RecordResurfaced(ctx, me, ask.ID); err != nil {
		t.Fatal(err)
	}
	ask, _ = r.st.GetAsk(ctx, me, ask.ID)
	if ShouldResurface(ask, expTopic, r.now, brief) {
		t.Fatal("resurfaced twice")
	}

	// An offer that ends: the sweep expires and archives it and closes its Ask.
	ends := r.now.Add(2 * time.Hour)
	offer := r.apply(me, Update{Key: "offer:lumora-cyber", Kind: ab.KindMoneyOffer, Title: "Lumora offer",
		Facts:    []store.FactInput{{Slot: "offer", Value: "50% off Creator"}, {Slot: "ends_at", Value: "Mon 11:59 PM ET", ValidTo: &ends}},
		Question: "Take the Creator plan at 50% off?"})
	if offer.Topic.ExpiresAt == nil || !offer.Topic.ExpiresAt.Equal(ends) || offer.AskOpened == nil {
		t.Fatalf("offer %+v", offer)
	}
	r.advance(3 * time.Hour)
	sw, err = r.svc.Sweep(ctx, me, r.now)
	if err != nil || !has(sw.Expired, offer.Topic.ID) || !has(sw.Archived, offer.Topic.ID) {
		t.Fatalf("sweep %+v %v", sw, err)
	}
	got, _ := r.st.GetTopic(ctx, me, offer.Topic.ID)
	if got.State != ab.StateExpired || got.ArchivedAt == nil || got.NeedsYou != 0 {
		t.Fatalf("offer after sweep %+v", got)
	}
	asks, _ := r.st.AsksOf(ctx, me, offer.Topic.ID)
	if len(asks) != 1 || asks[0].ClosedAt == nil || asks[0].AnsweredAt != nil {
		t.Fatalf("offer ask not closed silently %+v", asks)
	}
	today, _ = r.svc.Today(ctx, me, r.now)
	if today.FoldedToday != 1 || has(ids(today.NeedsYou), offer.Topic.ID) || has(ids(today.Moving), offer.Topic.ID) {
		t.Fatalf("today after expiry %+v", today)
	}

	// A new cancellation after the trip expires opens a NEW topic that follows it.
	r.advance(5 * 24 * time.Hour)
	if _, err := r.svc.Sweep(ctx, me, r.now); err != nil {
		t.Fatal(err)
	}
	next := r.apply(me, Update{Key: "booking:QX7J2P", Kind: ab.KindTravel, Title: "Boston trip",
		Facts: []store.FactInput{{Slot: "status", Value: "cancelled again"}}})
	if !next.Created || next.Topic.Follows != trip.Topic.ID {
		t.Fatalf("follow-up %+v", next.Topic)
	}
}

func TestApplyReopensAResolvedTopicOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	a := r.apply(me, Update{Key: "booking:Z", Kind: ab.KindTravel, Title: "Boston trip", Facts: []store.FactInput{{Slot: "status", Value: "confirmed"}}})
	if _, err := r.st.UpdateTopic(ctx, me, a.Topic.ID, a.Topic.Rev, func(x *ab.Topic) error { x.State = ab.StateResolved; return nil }); err != nil {
		t.Fatal(err)
	}
	re := r.apply(me, Update{Key: "booking:Z", Kind: ab.KindTravel, Reopen: true, Facts: []store.FactInput{{Slot: "status", Value: "cancelled again"}}})
	if re.Created || re.Topic.ID != a.Topic.ID || !re.Topic.State.Open() || !re.Reopened {
		t.Fatalf("reopen %+v", re)
	}
}

func TestApplyPlacesAThreadInANamedChannel(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	ch, err := r.st.CreateTopic(ctx, ab.Topic{Scope: me, Kind: ab.KindGeneric, Class: ab.ClassCollection, Key: "channel:travel", Title: "travel", Origin: ab.OriginAuto})
	if err != nil {
		t.Fatal(err)
	}
	none := r.apply(me, Update{Key: "booking:A", Kind: ab.KindTravel, Title: "Austin trip"})
	if none.Topic.Channel != "" {
		t.Fatalf("placed without a channel: %s", none.Topic.Channel)
	}
	placed := r.apply(me, Update{Key: "booking:B", Kind: ab.KindTravel, Title: "Boston trip", Channel: "travel"})
	if placed.Topic.Channel != ch.ID {
		t.Fatalf("channel %q, want %s", placed.Topic.Channel, ch.ID)
	}
	if _, err := r.svc.Apply(ctx, me, Update{Key: "booking:C", Kind: ab.KindTravel, Title: "Chicago trip", Channel: "nosuch"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
	today, _ := r.svc.Today(ctx, me, r.now)
	if has(ids(today.Moving), ch.ID) || has(ids(today.NeedsYou), ch.ID) {
		t.Fatal("a channel is listed as a thread on Today")
	}
}

func TestApplyBackfillsAsOfItsTime(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	past := t0.Add(-20 * 24 * time.Hour)
	a := r.apply(ab.ScopePersonal, Update{At: past, Key: "booking:old", Kind: ab.KindTravel, Title: "Denver trip",
		Facts: []store.FactInput{{Slot: "status", Value: "confirmed"}}})
	if !a.Topic.CreatedAt.Equal(past) {
		t.Fatalf("created %v, want %v", a.Topic.CreatedAt, past)
	}
	hist, _ := r.st.FactHistory(ctx, ab.ScopePersonal, a.Topic.ID)
	if len(hist) != 1 || !hist[0].RecordedAt.Equal(past) {
		t.Fatalf("fact recorded %+v", hist)
	}
}

func TestScopeWall(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	org := ab.OrgScope("acme")
	mine := r.apply(ab.ScopePersonal, Update{Key: "booking:P", Kind: ab.KindTravel, Title: "Paris trip", Question: "Upgrade?"})
	theirs := r.apply(org, Update{MatchID: mine.Topic.ID, Key: "booking:P", Kind: ab.KindTravel, Title: "Team offsite",
		Facts: []store.FactInput{{Slot: "status", Value: "booked"}}})
	if !theirs.Created || theirs.Topic.ID == mine.Topic.ID || theirs.Topic.Scope != org {
		t.Fatalf("an org update reached a personal topic: %+v", theirs.Topic)
	}
	still, _ := r.st.GetTopic(ctx, ab.ScopePersonal, mine.Topic.ID)
	if len(still.Facts) != 0 || still.Rev != mine.Topic.Rev {
		t.Fatalf("personal topic touched: %+v", still)
	}
	today, _ := r.svc.Today(ctx, org, r.now)
	if has(ids(today.NeedsYou), mine.Topic.ID) || has(ids(today.Moving), mine.Topic.ID) {
		t.Fatal("personal topic on the org's Today")
	}
	if _, err := r.st.AnswerAsk(ctx, org, mine.AskOpened.ID, "yes"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("org answered a personal ask: %v", err)
	}
	if _, err := r.svc.Apply(ctx, "nowhere", Update{Key: "k", Kind: ab.KindGeneric, Title: "x"}); err == nil {
		t.Fatal("an invalid scope was accepted")
	}
}

func TestStaleRevisionIsRefused(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	a := r.apply(ab.ScopePersonal, Update{Key: "booking:S", Kind: ab.KindTravel, Title: "Seattle trip"})
	seen := a.Topic.Rev
	r.apply(ab.ScopePersonal, Update{Key: "booking:S", Kind: ab.KindTravel, Facts: []store.FactInput{{Slot: "status", Value: "delayed"}}})
	if _, err := r.st.UpdateTopic(ctx, ab.ScopePersonal, a.Topic.ID, seen, func(x *ab.Topic) error { x.State = ab.StateDismissed; return nil }); !errors.Is(err, store.ErrStale) {
		t.Fatalf("dismiss on an old screen: %v, want ErrStale", err)
	}
}

func hasChange(cs []Change, want Change) bool {
	for _, c := range cs {
		if c == want {
			return true
		}
	}
	return false
}

func hasSuperseded(fs []ab.Fact, slot, value string) bool {
	for _, f := range fs {
		if f.Slot == slot && f.Value == value && !f.Current() {
			return true
		}
	}
	return false
}

func TestTodayKeepsYourNextStepWhenItsAskAged(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	me := ab.ScopePersonal
	due := r.now.Add(32 * time.Hour) // the day the Ask has aged by
	a := r.apply(me, Update{Key: "commit:deck", Kind: ab.KindCommitment, Title: "Send the deck",
		Next: ab.Next{Step: "send the deck", Owner: ab.OwnerMe, DueAt: &due}, Question: "Use the Q3 version?"})
	r.advance(30 * time.Hour)
	today, err := r.svc.Today(ctx, me, r.now)
	if err != nil || !has(ids(today.NeedsYou), a.Topic.ID) || len(today.StillOpen) != 1 {
		t.Fatalf("your own next step left Needs you: %v %+v %v", ids(today.NeedsYou), today.StillOpen, err)
	}
	b := r.apply(me, Update{Key: "incident:db", Kind: ab.KindIncident, Title: "DB slow", Facts: []store.FactInput{{Slot: "status", Value: "investigating"}}})
	today, _ = r.svc.Today(ctx, me, r.now)
	if has(ids(today.Moving), b.Topic.ID) {
		t.Fatal("a thread with no unread post is Moving")
	}
	p, err := r.st.AppendPost(ctx, me, ab.Post{TopicID: b.Topic.ID, Author: ab.AuthorAfi, Kind: ab.PostNew})
	if err != nil {
		t.Fatal(err)
	}
	today, _ = r.svc.Today(ctx, me, r.now)
	if !has(ids(today.Moving), b.Topic.ID) {
		t.Fatal("an unread thread is not Moving")
	}
	if err := r.st.MarkSeen(ctx, me, b.Topic.ID, p.Seq); err != nil {
		t.Fatal(err)
	}
	if today, _ = r.svc.Today(ctx, me, r.now); has(ids(today.Moving), b.Topic.ID) {
		t.Fatal("a read thread is still Moving")
	}
}
