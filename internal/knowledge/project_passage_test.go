package knowledge_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

func TestProjectCollectionCombinesKeptAndLearnedPages(t *testing.T) {
	v := collectionFixture(t, `{
		"sources":{
			"workstream-file:cedar/f@abc":{"session":"workstream:cedar"},
			"chat":{"session":"chat","provenance":{"locator":{"project_id":"cedar","project_space":"personal"}}},
			"other":{"session":"other","provenance":{"locator":{"project_id":"other","project_space":"personal"}}}
		},
		"notes":[
			{"id":"old","kind":"subject","folder":["Cedar Launch Proof"],"original_evidence":[{"source":"workstream-file:cedar/f@abc"}]},
			{"id":"new","kind":"subject","folder":["Cedar Thursday Releases"],"original_evidence":[{"source":"chat"}]},
			{"id":"other","kind":"subject","folder":["Cedar Thursday Releases"],"original_evidence":[{"source":"other"}]}
		]
	}`)
	manual, err := v.CreateCollection("Cedar Launch Proof")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Collections) != 3 {
		t.Fatalf("want two projects and a manual collection, got %+v", snapshot.Collections)
	}
	keep := knowledge.Source{ID: "desk:reply", Session: "s", TS: "2026-11-29T12:00:00Z", Role: "assistant", Text: "Verify the build."}
	if err := v.KeepProjectPassage(keep, "cedar", "Checklist"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"project:cedar": true, "project:other": true, manual.ID: true}
	for _, c := range snapshot.Collections {
		if !want[c.ID] {
			t.Fatalf("unexpected collection %+v", c)
		}
		delete(want, c.ID)
	}
	if len(want) > 0 {
		t.Fatalf("missing collections %v", want)
	}
	for _, page := range snapshot.Pages {
		if page.Kind == "subject" && page.ID != "other" && page.Collection != "project:cedar" {
			t.Fatalf("page %q belongs to %q", page.ID, page.Collection)
		}
	}
}

func TestKeepProjectPassageReusesSavedReplyAcrossEntryIDs(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	source := knowledge.Source{ID: "desk:live", Session: "s", TS: "2026-11-29T12:00:00Z", Role: "assistant", Text: "Verify the build."}
	if err := v.KeepProjectPassage(source, "cedar", "Checklist"); err != nil {
		t.Fatal(err)
	}
	before, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	source.ID = "desk:history"
	if err := v.KeepProjectPassage(source, "cedar", "Renamed chat"); err != nil {
		t.Fatal(err)
	}
	after, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Collections) != 1 || len(after.Pages) != 1 || after.Pages[0].ID != before.Pages[0].ID || after.Revision != before.Revision {
		t.Fatalf("repeat Keep changed the publication: %+v", after)
	}
	source.Text = "Publish the release."
	if err := v.KeepProjectPassage(source, "cedar", "Checklist"); err != nil {
		t.Fatal(err)
	}
	after, err = v.Snapshot()
	if err != nil || len(after.Pages) != 2 {
		t.Fatalf("distinct passage was lost: %+v, %v", after.Pages, err)
	}
}
