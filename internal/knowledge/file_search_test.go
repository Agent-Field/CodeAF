package knowledge

import (
	"testing"
	"time"
)

func TestFileSearchRespectsPublishedCitationsAndPageRemoval(t *testing.T) {
	v := Open(t.TempDir())
	source := Source{
		ID: WorkstreamFileSourcePrefix + "ws-7/brief@hash", Session: "workstream:ws-7",
		Name: "Brief", Text: "The visible quasar. An unpublished detail.",
		TS: time.Now().UTC().Format(time.RFC3339Nano), Role: "user", Kind: KindWorkstreamFile,
	}
	if err := v.Admit(source); err != nil {
		t.Fatal(err)
	}
	db, err := v.database()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE events SET status='done' WHERE partition='profile' AND id=?", source.ID); err != nil {
		t.Fatal(err)
	}
	page := Page{ID: "guide", Title: "Guide", Revision: "r1", Evidence: []Evidence{{Source: source.ID, Quote: "The visible quasar."}}}
	if err := storePages(tx, []Page{page}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	check := func(query string, want int) {
		t.Helper()
		hits, err := v.SearchFileSources(query, 30)
		if err != nil || len(hits) != want {
			t.Fatalf("search %q = %+v, %v, want %d hits", query, hits, err, want)
		}
	}
	check("quasar", 1)
	check("unpublished", 0)
	if err := v.DeletePage(page.ID, page.Revision); err != nil {
		t.Fatal(err)
	}
	check("quasar", 0)
}
