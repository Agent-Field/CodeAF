package knowledge

import "testing"

// An abstention names the pages and sections it read, from what was sent and
// not from anything the model said.
func TestRecallResultNamesWhatItRead(t *testing.T) {
	sections := []RecallSection{{Page: "a", SectionID: "s1"}, {Page: "b", SectionID: "s1"}, {Page: "a", SectionID: "s2"}}
	out, err := DecodeRecallResult(`{"answer":"","abstain":true,"citations":[],"read":[{"page":"made-up","section_ids":["x"]}]}`, "m", sections)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Read) != 2 || out.Read[0].Page != "a" || len(out.Read[0].SectionIDs) != 2 || out.Read[1].Page != "b" {
		t.Fatalf("read = %+v", out.Read)
	}
}
