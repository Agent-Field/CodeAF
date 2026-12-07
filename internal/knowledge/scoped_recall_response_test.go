package knowledge

import "testing"

func TestDecodeRecallResultVerifiesCitationsInsideJSONFence(t *testing.T) {
	sections := []RecallSection{{Page: "release-rules", SectionID: "s1", Text: "Releases are allowed only on Thursdays."}}
	for _, tc := range []struct {
		name, citation string
		wantError      bool
	}{
		{"chosen source", `{"page":"release-rules","section_id":"s1","quote":"only on Thursdays"}`, false},
		{"unselected section", `{"page":"release-rules","section_id":"s2","quote":"only on Thursdays"}`, true},
		{"fabricated quote", `{"page":"release-rules","section_id":"s1","quote":"only on Fridays"}`, true},
		{"no citation", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "```json\n" + `{"answer":"Thursdays.","abstain":false,"citations":[` + tc.citation + "]}\n```"
			out, err := DecodeRecallResult(raw, "fixture/model", sections)
			if (err != nil) != tc.wantError {
				t.Fatalf("result=%+v, error=%v, want error=%v", out, err, tc.wantError)
			}
		})
	}
}
