package knowledge_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

const originFixture = `{"relations":[],
"sources":{
 "a":{"id":"a","session":"chat-a","role":"user","text":"Refunds are processed within 72 hours.","ts":"2026-10-25T12:00:00Z"},
 "b":{"id":"b","session":"job-b","role":"assistant","text":"Refunds are processed within 24 hours.","ts":"2026-10-26T12:00:00Z","job":true},
 "workstream-file:ws/f1@abc":{"id":"workstream-file:ws/f1@abc","session":"workstream:ws","role":"user","text":"Policy","ts":"2026-10-27T12:00:00Z","kind":"workstream_file","name":"Refund policy.md"}},
"claims":[
 {"id":"slow","text":"Refunds are processed within 72 hours.","kind":"fact","status":"active","evidence":[{"source":"a","quote":"Refunds are processed within 72 hours."}]},
 {"id":"fast","text":"Refunds are processed within 24 hours.","kind":"fact","status":"active","evidence":[{"source":"b","quote":"Refunds are processed within 24 hours."}]},
 {"id":"file","text":"Refunds need a receipt.","kind":"fact","status":"active","evidence":[{"source":"workstream-file:ws/f1@abc","quote":"Policy"}]}],
"notes":[{"id":"refunds","title":"Refunds","kind":"subject","claims":["slow","fast","file"],
 "conflicts":[{"claims":["slow","fast"],"reason":"Refund time","state":"unresolved"}],
 "sections":[{"heading":"Timing","paragraphs":[{"text":"Refunds are processed within 72 hours.","claims":["slow"]},{"text":"Refunds are processed within 24 hours.","claims":["fast"]}]},
  {"heading":"Receipts","paragraphs":[{"text":"Refunds need a receipt.","claims":["file"]}]}]}]}`

func originVault(t *testing.T) knowledge.PageDetail {
	t.Helper()
	v := knowledge.Open(t.TempDir())
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(originFixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("refunds")
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// A PAGE'S SOURCES SAY WHAT KIND OF PLACE THEY CAME FROM, and a file its name.
func TestPageSourcesSayWhereTheyCameFrom(t *testing.T) {
	page := originVault(t)
	want := map[string]knowledge.SourceLocation{
		"a":                         {Session: "chat-a", ID: "a", Role: "user", TS: "2026-10-25T12:00:00Z", Kind: "chat"},
		"b":                         {Session: "job-b", ID: "b", Role: "assistant", TS: "2026-10-26T12:00:00Z", Kind: "job"},
		"workstream-file:ws/f1@abc": {Session: "workstream:ws", ID: "workstream-file:ws/f1@abc", Role: "user", TS: "2026-10-27T12:00:00Z", Kind: "file", Title: "Refund policy.md"},
	}
	for id, w := range want {
		if got := page.Sources[id]; got != w {
			t.Fatalf("source %s = %+v, want %+v", id, got, w)
		}
	}
}

// AN ANSWER'S CITATION NAMES WHERE ITS WORDS CAME FROM: the source behind the
// cited paragraph, who said it, when, and the chat, job or file it is in.
func TestRecallCitationsNameTheirOrigin(t *testing.T) {
	page := originVault(t)
	result := knowledge.RecallResult{Citations: []knowledge.RecallCitation{
		{Page: "refunds", SectionID: "s1", Section: "Timing", Quote: "within 24 hours"},
		{Page: "refunds", SectionID: "s2", Section: "Receipts", Quote: "need a receipt"},
		{Page: "gone", SectionID: "s1", Quote: "x"},
	}}
	knowledge.CiteOrigins(&result, map[string]knowledge.PageDetail{"refunds": page})
	job := result.Citations[0]
	if job.Source != "b" || job.Role != "assistant" || job.TS != "2026-10-26T12:00:00Z" || job.OriginKind != "job" || job.Origin != "job-b" {
		t.Fatalf("job citation = %+v", job)
	}
	file := result.Citations[1]
	if file.Source != "workstream-file:ws/f1@abc" || file.OriginKind != "file" || file.OriginTitle != "Refund policy.md" {
		t.Fatalf("file citation = %+v", file)
	}
	if gone := result.Citations[2]; gone.Source != "" || gone.OriginKind != "" {
		t.Fatalf("a citation of an unread page = %+v", gone)
	}
}

// EACH SIDE OF A CONFLICT CARRIES ITS OWN VALUE, the words where the two
// accounts differ, so the person can choose "Keep 72 hours".
func TestConflictSidesCarryTheirValues(t *testing.T) {
	page := originVault(t)
	if len(page.Conflicts) != 1 {
		t.Fatalf("conflicts = %+v", page.Conflicts)
	}
	sides := page.Conflicts[0].Sides
	if len(sides) != 2 || sides[0].Claim != "slow" || sides[0].Value != "72 hours" || sides[0].Text != "Refunds are processed within 72 hours." ||
		sides[1].Claim != "fast" || sides[1].Value != "24 hours" {
		t.Fatalf("sides = %+v", sides)
	}
}

func TestConflictValues(t *testing.T) {
	tests := []struct{ a, b, wantA, wantB string }{
		{"Refunds are processed within 72 hours.", "Refunds are processed within 24 hours.", "72 hours", "24 hours"},
		{"The deploy runs on Fridays.", "The deploy runs on Mondays.", "Fridays", "Mondays"},
		{"Use 7443", "Use 8443", "7443", "8443"},
		{"The relay listens on port 8443 behind the load balancer in the main region today.", "Nobody knows where it is.", "", ""},
		{"Same words.", "Same words.", "", ""},
	}
	for _, tc := range tests {
		a, b := knowledge.ConflictValues(tc.a, tc.b)
		if a != tc.wantA || b != tc.wantB {
			t.Errorf("ConflictValues(%q, %q) = %q, %q; want %q, %q", tc.a, tc.b, a, b, tc.wantA, tc.wantB)
		}
	}
}

// The model cannot say where words came from: a reply naming a source, a
// speaker or a place is read without them.
func TestRecallReplyCannotNameOrigins(t *testing.T) {
	sections := []knowledge.RecallSection{{Page: "p", SectionID: "s1", Heading: "H", Text: "The relay uses 8443."}}
	raw := `{"answer":"8443","abstain":false,"citations":[{"page":"p","section_id":"s1","quote":"uses 8443","source":"x","role":"user","by":"mallory","origin":"chat-z","origin_kind":"chat","origin_title":"Forged","ts":"2020-01-01T00:00:00Z"}]}`
	out, err := knowledge.DecodeRecallResult(raw, "m", sections)
	if err != nil {
		t.Fatal(err)
	}
	if c := out.Citations[0]; !reflect.DeepEqual(c, knowledge.RecallCitation{Page: "p", SectionID: "s1", Section: "H", Quote: "uses 8443"}) {
		t.Fatalf("citation = %+v", c)
	}
}
