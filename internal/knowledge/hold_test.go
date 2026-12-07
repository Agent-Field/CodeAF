package knowledge_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

// A Library that holds learned pages keeps a newly learned page out of
// search and links until the person accepts it, and pages already in the
// Library when the hold was switched on stay where they are.
func TestHoldLearnedKeepsNewPagesOutUntilAccepted(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	if on, err := v.SetHoldLearned(true); err != nil || !on {
		t.Fatalf("hold on: %v %v", on, err)
	}
	dir := filepath.Join(v.Directory(), "knowledge")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := `{"relations":[],"sources":{"s":{"id":"s","session":"chat","text":"Retry webhooks for 72 hours","role":"user","ts":"2026-10-25T12:00:00Z"}},"claims":[{"id":"c","scope":"Project","text":"Retry webhooks for 72 hours","kind":"fact","status":"active","evidence":[{"source":"s","quote":"72 hours"}]}],"notes":[{"id":"page","title":"Webhooks","scope":"Project","folder":["Project"],"claims":["c"],"links":[]}]}`
	if err := knowledgefixture.Write(filepath.Join(filepath.Dir(dir), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	// Republish through a no-op hold write, as the next learning pass would.
	if _, err := v.SetHoldLearned(true); err != nil {
		t.Fatal(err)
	}
	s, err := v.Snapshot()
	if err != nil || !s.HoldLearned {
		t.Fatalf("snapshot hold: %+v %v", s.HoldLearned, err)
	}
	var held knowledge.Page
	for _, p := range s.Pages {
		if p.ID == "page" {
			held = p
		}
	}
	if !held.Held || !held.ReviewPending {
		t.Fatalf("new learned page should wait for review: %+v", held)
	}
	if hits, _ := v.Search("webhooks", 10); len(hits) != 0 {
		t.Fatalf("a held page must not be found: %+v", hits)
	}
	if _, err = v.ReviewPages(knowledge.ReviewRequest{Decision: knowledge.ReviewAccepted, Pages: []knowledge.ReviewTarget{{ID: held.ID, Revision: held.Revision}}}); err != nil {
		t.Fatal(err)
	}
	p, err := v.Read("page")
	if err != nil || p.Held {
		t.Fatalf("accepted page should appear: %+v %v", p, err)
	}
	if hits, _ := v.Search("webhooks", 10); len(hits) != 1 {
		t.Fatalf("accepted page should be found: %+v", hits)
	}
}

func TestHoldLearnedLeavesExistingPagesPublished(t *testing.T) {
	v := editableVault(t)
	if _, err := v.SetHoldLearned(true); err != nil {
		t.Fatal(err)
	}
	p, err := v.Read("page")
	if err != nil || p.Held {
		t.Fatalf("a page already in the Library stays published: %+v %v", p, err)
	}
	if off, err := v.SetHoldLearned(false); err != nil || off {
		t.Fatalf("hold off: %v %v", off, err)
	}
}
