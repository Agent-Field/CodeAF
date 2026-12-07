package store_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A FACTORY KNOWS WHETHER IT HAS EVER RUN A JOB. One whose history began with
// its first job says so for certain: never run until a job first starts, then
// when and which job, and clearing jobs later does not forget it. A factory
// that had jobs before it kept this history cannot say "never"; it names the
// earliest run its jobs still show.
func TestAFactoryRemembersItsFirstRun(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if h, err := st.RunHistory(); err != nil || !h.Complete || h.FirstRunAt != nil {
		t.Fatalf("a new factory: %+v %v", h, err)
	}
	it, err := st.Create(factory.Item{Kind: factory.KindIssue, Title: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := st.RunHistory(); !h.NeverRun() {
		t.Fatalf("a job that never started made the factory run: %+v", h)
	}
	started := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	run := func(id int, at time.Time) {
		if err := st.Update(id, func(it *factory.Item) error {
			it.Stream = &factory.Stream{Started: at}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	run(it.ID, started)
	second, _ := st.Create(factory.Item{Kind: factory.KindIssue, Title: "second"})
	run(second.ID, started.Add(time.Hour))
	h, _ := st.RunHistory()
	if h.NeverRun() || h.FirstRunAt == nil || !h.FirstRunAt.Equal(started) || h.FirstRunJob != it.ID {
		t.Fatalf("first run: %+v", h)
	}

	// A factory from before the history: its jobs exist, its history file
	// does not.
	dir := t.TempDir()
	older, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := older.Create(factory.Item{Kind: factory.KindIssue, Title: "before history"})
	if err := older.Update(old.ID, func(it *factory.Item) error {
		it.Stream = &factory.Stream{Started: started}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, store.RunHistoryFile)); err != nil {
		t.Fatal(err)
	}
	h, _ = older.RunHistory()
	if h.Complete || h.NeverRun() || h.FirstRunAt == nil || !h.FirstRunAt.Equal(started) {
		t.Fatalf("a factory with jobs before its history: %+v", h)
	}
}
