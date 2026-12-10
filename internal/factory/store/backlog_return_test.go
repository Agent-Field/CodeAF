package store_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestStartedJobReturnsAlwaysExplainWhy(t *testing.T) {
	for _, reason := range []string{"Runner lost its lease.", "This machine could not start the job.", "Could not confirm Stop before publishing.", "No computer picked this job up in time.", "Job budget reached.", "The job's person was removed."} {
		t.Run(reason, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			it, err := st.Create(factory.Item{Title: "started", State: factory.StateRunning, Question: reason})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Update(it.ID, func(it *factory.Item) error { it.State = factory.StateNew; return nil }); err != nil {
				t.Fatal(err)
			}
			got, err := st.Get(it.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Stream == nil || len(got.Stream.Log) != 1 {
				t.Fatal("return must have exactly one reason in its log")
			}
		})
	}
}

func TestBringBackClearsRunWithoutFallbackReason(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	job, err := st.Create(factory.Item{
		Title: "dropped", State: factory.StateDismissed, DoneHow: "dropped",
		Stream: &factory.Stream{Started: time.Now(), Ended: time.Now(), Log: []factory.LogLine{{Text: "old run"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(job.ID, func(it *factory.Item) error {
		it.State, it.DoneHow, it.Stream = factory.StateNew, "", nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != factory.StateNew || got.Stream != nil {
		t.Fatalf("Bring back must leave a fresh job: state=%s has_stream=%t", got.State, got.Stream != nil)
	}
}
