package knowledge_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

func TestPersonalPageDraftInCollection(t *testing.T) {
	profile := t.TempDir()
	if err := config.WriteMemoryEnabled(profile, false); err != nil {
		t.Fatal(err)
	}
	v := knowledge.Open(profile)
	c, err := v.CreateCollection("Billing")
	if err != nil {
		t.Fatal(err)
	}
	p, err := v.CreatePage(knowledge.PageCreate{Collection: c.ID, Title: "Retry policy", Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	s, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if s.Enabled || len(s.Collections) != 1 || len(s.Pages) != 1 || s.Pages[0].Collection != c.ID || !s.Pages[0].Draft || p.Revision == "" {
		t.Fatalf("draft and collection missing from snapshot: %+v", s)
	}
	if err := v.EditPage(p.ID, p.Revision, "Only retry a signed webhook."); err != nil {
		t.Fatal(err)
	}
	hits, err := v.Search("signed webhook", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("draft searchable: %v %v", hits, err)
	}
	if _, err := v.PublishPage(p.ID, p.Revision); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale publish: %v", err)
	}
	v = knowledge.Open(profile)
	draft, err := v.Read(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	published, err := v.PublishPage(draft.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	hits, err = v.Search("signed webhook", 10)
	if err != nil || len(hits) != 1 || hits[0].Page.ID != p.ID || published.Draft || len(published.Evidence) != 0 {
		t.Fatalf("published page: %+v, hits %v, err %v", published, hits, err)
	}
}

func TestPathNamedCollectionsKeepDistinctWorkspaceIdentity(t *testing.T) {
	first := filepath.Join(t.TempDir(), "shop")
	second := filepath.Join(t.TempDir(), "shop")
	publication := fmt.Sprintf(`{"notes":[
		{"id":"one","kind":"subject","title":"First shop","scope":%q,"folder":[%q]},
		{"id":"two","kind":"subject","title":"Second shop","scope":%q,"folder":[%q]}
	]}`, first, first, second, second)
	v := collectionFixture(t, publication)
	for i := 0; i < 2; i++ {
		snapshot, err := v.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		list := snapshot.Collections
		if len(list) != 2 || list[0].Title != "shop" || list[1].Title != "shop" || list[0].ID == list[1].ID {
			t.Fatalf("collections = %+v, want two distinct collections titled shop", list)
		}
	}
	page, err := v.Read("one")
	if err != nil {
		t.Fatal(err)
	}
	if page.Scope != first {
		t.Fatalf("scope = %q, want original workspace %q", page.Scope, first)
	}
}

func TestTopicMapMovesAndRenamesLearnedPages(t *testing.T) {
	v := editableVault(t)
	snap, err := v.Snapshot()
	if err != nil || len(snap.Collections) != 1 {
		t.Fatalf("collection: %+v %v", snap, err)
	}
	p, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	result, err := v.UpdateTopics(knowledge.TopicUpdate{Collection: snap.Collections[0].ID, Revision: snap.Revision, Moves: []knowledge.TopicMove{{ID: p.ID, Revision: p.Revision, Topic: "Planning"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.UpdateTopics(knowledge.TopicUpdate{Collection: snap.Collections[0].ID, Revision: snap.Revision, Rename: &knowledge.TopicRename{From: "Planning", To: "Architecture"}}); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale map update: %v", err)
	}
	if _, err = v.UpdateTopics(knowledge.TopicUpdate{Collection: snap.Collections[0].ID, Revision: result, Rename: &knowledge.TopicRename{From: "Planning", To: "Decisions"}}); err != nil {
		t.Fatal(err)
	}
	moved, err := v.Read(p.ID)
	if err != nil || len(moved.Folder) != 2 || moved.Folder[1] != "Decisions" || moved.Revision == p.Revision || moved.HumanEdited || len(moved.Evidence) != len(p.Evidence) {
		t.Fatalf("moved page: %+v %v", moved, err)
	}
}

func TestReviewLearnedPagesIsAtomicAndPersists(t *testing.T) {
	v := editableVault(t)
	p, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.ReviewPages(knowledge.ReviewRequest{Decision: "not_right", Pages: []knowledge.ReviewTarget{{ID: p.ID, Revision: "stale"}}}); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale review: %v", err)
	}
	result, err := v.ReviewPages(knowledge.ReviewRequest{Decision: "not_right", Pages: []knowledge.ReviewTarget{{ID: p.ID, Revision: p.Revision}}})
	if err != nil || len(result.Pages) != 1 || result.Pages[0].ID != p.ID {
		t.Fatalf("review receipt %+v %v", result, err)
	}
	p, err = v.Read(p.ID)
	if err != nil || p.Review == nil || p.Review.Decision != "not_right" || p.Review.At == "" || p.Review.ReviewedRevision == p.Revision || p.ReviewPending {
		t.Fatalf("review was not stored: %+v %v", p, err)
	}
}

func TestAcceptAllLearnedChecksSnapshot(t *testing.T) {
	v := editableVault(t)
	s, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	pending := false
	for _, p := range s.Pages {
		if p.ID == "page" {
			pending = p.ReviewPending
		}
	}
	if !pending {
		t.Fatal("the pre-existing learned page should be pending on read")
	}
	first, err := v.ReviewPages(knowledge.ReviewRequest{Decision: "accepted", All: true, Revision: s.Revision})
	if err != nil || len(first.Pages) != 1 {
		t.Fatalf("review receipt %+v %v", first, err)
	}
	if _, err := v.ReviewPages(knowledge.ReviewRequest{Decision: "accepted", All: true, Revision: s.Revision}); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale accept all: %v", err)
	}
	next, err := v.ReviewPages(knowledge.ReviewRequest{Decision: "accepted", All: true, Revision: first.Revision})
	if err != nil || len(next.Pages) != 0 {
		t.Fatalf("reviewed twice %+v %v", next, err)
	}
}

func TestSettleKeepsBothAccountsAndTheirEvidence(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	data, err := os.ReadFile("testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range s.Pages {
		if len(p.Conflicts) == 0 {
			continue
		}
		c := p.Conflicts[0]
		settled, err := v.SettlePageClaims(p.ID, p.Revision, knowledge.ConflictID(c), c.Claims, "Both versions apply.")
		if err != nil {
			t.Fatal(err)
		}
		if len(settled.Conflicts) != len(p.Conflicts)-1 || len(settled.Resolutions) != 1 || len(settled.Resolutions[0].KeepClaims) != len(c.Claims) || len(settled.Resolutions[0].Replaced) != 0 {
			t.Fatalf("settlement: %+v", settled)
		}
		detail, err := v.ReadDetail(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range c.Claims {
			present := false
			for _, d := range detail.ClaimDetails {
				if d.ID == id && d.Status == "active" && len(d.Evidence) > 0 && strings.Contains(detail.EditableMarkdown, d.Text) {
					present = true
				}
			}
			if !present {
				t.Errorf("missing active account %q in %+v", id, detail)
			}
		}
		return
	}
	t.Fatal("fixture has no conflict")
}

func TestGuideReadReportsOnlyCurrentEvidenceConfirmation(t *testing.T) {
	v := editableVault(t)
	read := func() (knowledge.PageDetail, *string) {
		t.Helper()
		p, err := v.ReadDetail("page")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		data, found := fields["last_confirmed_at"]
		var at *string
		if !found || json.Unmarshal(data, &at) != nil {
			t.Fatalf("last_confirmed_at = %s, present = %v", data, found)
		}
		return p, at
	}
	p, at := read()
	if at != nil {
		t.Fatalf("an imported guide reads as confirmed at %q", *at)
	}
	target := knowledge.ReviewTarget{ID: p.ID, Revision: p.Revision}
	if _, err := v.ReviewPages(knowledge.ReviewRequest{Decision: knowledge.ReviewAccepted, Pages: []knowledge.ReviewTarget{target}}); err != nil {
		t.Fatal(err)
	}
	p, at = read()
	if at == nil || p.Review == nil || *at != p.Review.At {
		t.Fatalf("accepted revision confirmation = %v, review = %+v", at, p.Review)
	}
	if parsed, err := time.Parse(time.RFC3339Nano, *at); err != nil || parsed.Location() != time.UTC {
		t.Fatalf("confirmation timestamp = %q, %v", *at, err)
	}
	if err := v.EditPage(p.ID, p.Revision, "Manually changed claim."); err != nil {
		t.Fatal(err)
	}
	if _, at := read(); at != nil {
		t.Fatalf("an edited guide reads as confirmed at %q", *at)
	}
}
