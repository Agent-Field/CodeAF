package knowledge

import "testing"

// A page's learned_at is its newest chat evidence; a person's deliberate add
// does not count.
func TestLearnedAtIsTheNewestChatEvidence(t *testing.T) {
	p := Page{
		Evidence: []Evidence{{Source: "chat-a", TS: "2026-11-30T10:00:00Z"}, {Source: KeptPassagePrefix + "x", TS: "2026-12-01T09:00:00Z"}},
		Sections: []Section{{Paragraphs: []Paragraph{{Evidence: []Evidence{{Source: "chat-b", TS: "2026-11-30T12:30:00Z"}}}}}},
	}
	if got := LearnedAt(p); got != "2026-11-30T12:30:00Z" {
		t.Fatalf("learned_at = %q", got)
	}
	if got := LearnedAt(Page{Evidence: []Evidence{{Source: KeptPassagePrefix + "x", TS: "2026-12-01T09:00:00Z"}}}); got != "" {
		t.Fatalf("a deliberate page learned_at = %q", got)
	}
}
