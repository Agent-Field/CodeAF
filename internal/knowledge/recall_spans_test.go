package knowledge

import "testing"

// A citation underlines only the words of the answer the model named and the
// answer really holds, in a browser's own string offsets.
func TestRecallSpansAreFoundInTheAnswer(t *testing.T) {
	sections := []RecallSection{{Page: "p", SectionID: "s1", Text: "Retries run for 72 hours."}}
	raw := `{"answer":"🙂 Webhooks retry for 72 hours.","abstain":false,"citations":[{"page":"p","section_id":"s1","quote":"Retries run for 72 hours.","answer_quotes":["72 hours","made up"]}]}`
	out, err := DecodeRecallResult(raw, "m", sections)
	if err != nil {
		t.Fatal(err)
	}
	spans := out.Citations[0].Spans
	// "🙂 Webhooks retry for " is 2 + 20 UTF-16 units.
	if len(spans) != 1 || spans[0].Start != 22 || spans[0].End != 30 {
		t.Fatalf("spans = %+v", spans)
	}
}
