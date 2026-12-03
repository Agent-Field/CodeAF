package kinds

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestBuiltinKindsRegistered(t *testing.T) {
	for _, k := range []ab.Kind{ab.KindTravel, ab.KindMoneyOffer, ab.KindCommitment, ab.KindMeetingPrep, ab.KindExpense, ab.KindIncident, ab.KindOpportunity, ab.KindGeneric} {
		if !ab.Default.Known(k) {
			t.Errorf("%s not registered", k)
		}
	}
	if ab.Default.Kind("plugin_unknown").Name != ab.KindGeneric {
		t.Error("unknown kind must fall back to generic")
	}
}

func TestOfferExpiresWhenItEnds(t *testing.T) {
	end := time.Date(2026, 12, 2, 4, 59, 0, 0, time.UTC) // Dec 1 11:59 PM Toronto
	topic := ab.Topic{Kind: ab.KindMoneyOffer, Facts: []ab.Fact{{Slot: "ends_at", Value: "Tue 1 Dec 11:59 PM ET", ValidTo: &end}}}
	got := ab.Default.Kind(ab.KindMoneyOffer).Expiry(topic, end)
	if got == nil || !got.Equal(end) {
		t.Fatalf("offer expiry = %v, want %v", got, end)
	}
}

func TestTripExpiresADayAfterLastLeg(t *testing.T) {
	arr := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
	old := arr.Add(48 * time.Hour)
	inv := arr
	topic := ab.Topic{Kind: ab.KindTravel, Facts: []ab.Fact{
		{Slot: "return", Value: "AC342", ValidTo: &old, InvalidAt: &inv, SupersededBy: "f2"},
		{Slot: "return", Value: "UA902", ValidTo: &arr},
	}}
	got := ab.Default.Kind(ab.KindTravel).Expiry(topic, arr)
	if want := arr.Add(24 * time.Hour); got == nil || !got.Equal(want) {
		t.Fatalf("trip expiry = %v, want %v (superseded legs must not count)", got, want)
	}
}
