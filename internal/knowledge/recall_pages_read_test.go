package knowledge

import "testing"

// An abstaining recall still says how many pages it read.
func TestAnAbstainingRecallSaysHowManyPagesItRead(t *testing.T) {
	sections := []RecallSection{{Page: "a", SectionID: "s1"}, {Page: "a", SectionID: "s2"}, {Page: "b", SectionID: "s1"}}
	out, err := DecodeRecallResult(`{"answer":"","abstain":true,"citations":[]}`, "m", sections)
	if err != nil || !out.Abstain || out.PagesRead != 2 {
		t.Fatalf("recall = %+v, %v", out, err)
	}
}
