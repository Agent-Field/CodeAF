package topics

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// A signal triaged as one kind can land on an open thread of another (a
// proven match, or the same key): its facts fill only the slots the
// thread's own kind has, and the rest are left out, never a failed write.
func TestFactsLandOnlyInTheThreadKindsSlots(t *testing.T) {
	r := newRig(t)
	opp := r.apply(ab.ScopePersonal, Update{Key: "deal:42", Title: "Pilot deal", Kind: ab.KindOpportunity,
		Facts: []store.FactInput{{Slot: "org", Value: "Northwind"}}}).Topic
	a, err := r.svc.Apply(t.Context(), ab.ScopePersonal, Update{Key: "trip:x", Title: "Trip", Kind: ab.KindTravel, MatchID: opp.ID,
		Facts: []store.FactInput{{Slot: "outbound", Value: "Mon 9 Mar 08:10"}, {Slot: "status", Value: "signed"}}})
	if err != nil {
		t.Fatalf("a fact outside the thread's slots failed the update: %v", err)
	}
	if a.Topic.ID != opp.ID {
		t.Fatalf("landed on %s, want the matched %s", a.Topic.ID, opp.ID)
	}
	if f, ok := a.Topic.CurrentFact("status"); !ok || f.Value != "signed" {
		t.Fatalf("status %+v %v; the slot the kind has is set", f, ok)
	}
	if _, ok := a.Topic.CurrentFact("outbound"); ok {
		t.Fatal("a travel slot was set on an opportunity")
	}
}

// The engine dates an offer from its end time, written as the mail writes
// it, whether or not the model said when it ends: the offer folds when it
// ends, and Today never shows it past then, even before the sweep runs.
func TestAnOfferExpiresAtTheEndItsSlotNames(t *testing.T) {
	r := newRig(t)
	zone := time.FixedZone("UTC-5", -5*3600)
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, zone)
	from := at
	a := r.apply(ab.ScopePersonal, Update{Key: "offer:k", Title: "Plan offer", Kind: ab.KindMoneyOffer, NeedsYou: true, At: at,
		Facts: []store.FactInput{{Slot: "ends_at", Value: "Tue 1 Dec 11:59 PM ET", ValidFrom: &from}}})
	want := time.Date(2026, 12, 1, 23, 59, 0, 0, zone)
	if a.Topic.ExpiresAt == nil || !a.Topic.ExpiresAt.Equal(want) {
		t.Fatalf("expires %v, want %v", a.Topic.ExpiresAt, want)
	}
	v, err := r.svc.Today(t.Context(), ab.ScopePersonal, want.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range v.NeedsYou {
		if row.ID == a.Topic.ID {
			t.Fatal("an offer past its end is on Today")
		}
	}
}

func TestWhenReadsTheDatesSlotsAreWrittenIn(t *testing.T) {
	ref := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Time{
		"2027-01-02T15:04:00Z":        time.Date(2027, 1, 2, 15, 4, 0, 0, time.UTC),
		"2027-01-02":                  time.Date(2027, 1, 2, 23, 59, 0, 0, time.UTC),
		"Sat 2 Jan, 8:10 AM, LIS→OPO": time.Date(2027, 1, 2, 8, 10, 0, 0, time.UTC),
		"Jan 3 18:05":                 time.Date(2027, 1, 3, 18, 5, 0, 0, time.UTC),
		"28 Dec":                      time.Date(2026, 12, 28, 23, 59, 0, 0, time.UTC),
		"Mon 4 Jan 2027 at 12:30 pm":  time.Date(2027, 1, 4, 12, 30, 0, 0, time.UTC),
	} {
		got, ok := When(v, ref)
		if !ok || !got.Equal(want) {
			t.Errorf("When(%q) = %v %v, want %v", v, got, ok, want)
		}
	}
	for _, v := range []string{"TP1350 on time", "seat 22A", "confirmed"} {
		if got, ok := When(v, ref); ok {
			t.Errorf("When(%q) = %v, want no date", v, got)
		}
	}
}

// A slot holds an absolute date: "today" and its kin are written as the
// day they meant when the signal arrived, so the value reads true tomorrow.
func TestSlotValuesHoldAbsoluteDays(t *testing.T) {
	r := newRig(t)
	zone := time.FixedZone("UTC-5", -5*3600)
	at := time.Date(2026, 11, 29, 13, 10, 0, 0, zone)
	from := at
	a := r.apply(ab.ScopePersonal, Update{Key: "trip:k", Title: "Trip", Kind: ab.KindTravel, At: at,
		Facts: []store.FactInput{{Slot: "outbound", Value: "TP1350 today 4:20 PM", ValidFrom: &from},
			{Slot: "return", Value: "Tomorrow, 6:05 PM", ValidFrom: &from}}})
	for slot, want := range map[string]string{"outbound": "TP1350 Sun 29 Nov 4:20 PM", "return": "Mon 30 Nov, 6:05 PM"} {
		if f, ok := a.Topic.CurrentFact(slot); !ok || f.Value != want {
			t.Errorf("%s = %q, want %q", slot, f.Value, want)
		}
	}
	if f, _ := a.Topic.CurrentFact("outbound"); f.ValidTo == nil || !f.ValidTo.Equal(time.Date(2026, 11, 29, 16, 20, 0, 0, zone)) {
		t.Errorf("outbound dated %v", f.ValidTo)
	}
}

// A date that does not exist is no date, and a time on a clock-change day
// is the wall-clock time the slot names.
func TestWhenRefusesImpossibleDaysAndKeepsTheWallClock(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	ref := time.Date(2026, 3, 1, 9, 0, 0, 0, ny)
	if at, ok := When("Tue 31 Feb", ref); ok {
		t.Fatalf("31 Feb read as %v", at)
	}
	at, ok := When("Sun 8 Mar 9:40 AM", ref)
	if !ok || at.Hour() != 9 || at.Minute() != 40 {
		t.Fatalf("9:40 AM on the change day read as %v", at)
	}
}
