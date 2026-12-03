package knowledge

import (
	"testing"
)

// A PAGE SAYS WHEN LEARNING LAST CHANGED IT. Review reads "learned 40m ago"
// from the publication that changed the page's learned words, not from its
// evidence's chat time; publishing the same words again keeps that time.
func TestAPageSaysWhenLearningLastChangedIt(t *testing.T) {
	v := Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	db, err := v.database()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	page := func(text string) Page {
		return Page{ID: "relay", Title: "Relay", Kind: "subject", Claims: []string{"port"},
			Sections: []Section{{Heading: "Port", Paragraphs: []Paragraph{{Text: text}}}},
			Evidence: []Evidence{{Source: "chat-a:1", Quote: text, TS: "2026-10-25T12:00:00Z", Role: "user"}}}
	}
	publish := func(p Page) Page {
		t.Helper()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err = storePages(tx, []Page{p}); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		stored, err := readPage(db, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	first := publish(page("Use 7443"))
	if first.LearnedAt == "" {
		t.Fatal("a page learned from a chat has no learned_at")
	}
	if again := publish(page("Use 7443")); again.LearnedAt != first.LearnedAt {
		t.Fatalf("same words moved learned_at: %q then %q", first.LearnedAt, again.LearnedAt)
	}
	if changed := publish(page("Use 7444")); changed.LearnedAt == "" || changed.LearnedAt < first.LearnedAt {
		t.Fatalf("changed words: learned_at %q after %q", changed.LearnedAt, first.LearnedAt)
	}
}
