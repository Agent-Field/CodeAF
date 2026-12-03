package knowledge

import "testing"

func TestAnAbstainedRecallSaysWhyTheClosestChosenPageFallsShort(t *testing.T) {
	sections := []RecallSection{{Page: "refunds", SectionID: "s1", Heading: "Monthly", Text: "Monthly plans refund within 14 days."}}
	got, err := DecodeRecallResult(`{"answer":"","abstain":true,"citations":[],"short_of":{"page":"refunds","why":"Covers monthly plans only, not annual ones."}}`, "m", sections)
	if err != nil || got.ShortOf == nil || got.ShortOf.Page != "refunds" {
		t.Fatalf("short_of: %+v %v", got.ShortOf, err)
	}
	got, _ = DecodeRecallResult(`{"answer":"","abstain":true,"citations":[],"short_of":{"page":"elsewhere","why":"x"}}`, "m", sections)
	if got.ShortOf != nil {
		t.Fatal("a page that was not chosen is never named")
	}
	got, _ = DecodeRecallResult(`{"answer":"Within 14 days.","abstain":false,"citations":[{"page":"refunds","section_id":"s1","quote":"refund within 14 days"}],"short_of":{"page":"refunds","why":"x"}}`, "m", sections)
	if got.ShortOf != nil {
		t.Fatal("an answered recall carries no shortfall")
	}
}
