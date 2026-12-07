package store_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// EACH LIBRARY PIPELINE SAYS WHO CHANGED IT LAST ("Priya · 2d"). A write
// stamps only the pipelines whose steps it changed, a pipeline it leaves as
// it was keeps its own last change, and one it removes is forgotten.
func TestEachLibraryPipelineSaysWhoChangedItLast(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(text, by string, at time.Time, expect int) store.KeptLibrary {
		t.Helper()
		data, refused := pipeline.CheckLibrary(text)
		if refused != "" {
			t.Fatal(refused)
		}
		kept, err := st.SetPipelineLibrary(string(data), factory.RulesChange{ChangedBy: by, ChangedAt: &at}, expect)
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	monday := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	tuesday := monday.Add(24 * time.Hour)
	write("pipeline:\n  docs: [write, proof]\n  quick: [write]\n", "priya", monday, 1)
	kept := write("pipeline:\n  docs: [write, proof]\n  quick: [write, review]\n", "raj", tuesday, 2)
	docs, quick := kept.Pipelines["docs"], kept.Pipelines["quick"]
	if docs.ChangedBy != "priya" || !docs.ChangedAt.Equal(monday) {
		t.Fatalf("docs, untouched by raj: %+v", docs)
	}
	if quick.ChangedBy != "raj" || !quick.ChangedAt.Equal(tuesday) {
		t.Fatalf("quick, changed by raj: %+v", quick)
	}
	kept = write("pipeline:\n  quick: [write, review]\n", "raj", tuesday.Add(time.Hour), 3)
	if _, ok := kept.Pipelines["docs"]; ok || kept.Pipelines["quick"].ChangedBy != "raj" || !kept.Pipelines["quick"].ChangedAt.Equal(tuesday) {
		t.Fatalf("after removing docs: %+v", kept.Pipelines)
	}
	again, err := st.PipelineLibrary()
	if err != nil || again.Pipelines["quick"].ChangedBy != "raj" {
		t.Fatalf("read back: %+v %v", again.Pipelines, err)
	}
}
