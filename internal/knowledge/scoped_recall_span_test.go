package knowledge

import "testing"

func TestDecodeRecallResultPlacesClaimSpans(t *testing.T) {
	sections := []RecallSection{{Page: "p1", SectionID: "s1", Heading: "Deploys", Text: "Deploys run on Fridays. Rollback uses the blue slot."}}
	raw := `{"answer":"Héllo: deploys run on Fridays, and rollback uses the blue slot.","abstain":false,"citations":[
		{"page":"p1","section_id":"s1","quote":"Deploys run on Fridays.","claim":"deploys run on Fridays"},
		{"page":"p1","section_id":"s1","quote":"Rollback uses the blue slot.","claim":"not in the answer"}]}`
	out, err := DecodeRecallResult(raw, "m", sections)
	if err != nil {
		t.Fatal(err)
	}
	first := out.Citations[0].Span
	// "Héllo: " is 7 UTF-16 units; the claim is 22 units long.
	if first == nil || first.Start != 7 || first.End != 29 || first.Text != "deploys run on Fridays" {
		t.Fatalf("first span = %+v", first)
	}
	if out.Citations[1].Span != nil {
		t.Fatalf("a claim missing from the answer must not get a span: %+v", out.Citations[1].Span)
	}
}
