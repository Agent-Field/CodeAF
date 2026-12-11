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

// The store's fallback stands down only for a last line that says why this
// return happened: the worker's refusal, or the job's recorded failure. A
// failure left from an earlier step is not that reason.
func TestBacklogReturnFallbackIgnoresAStaleFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		line    factory.LogLine
		failure string
		added   bool
	}{
		{"an earlier step's failure", factory.LogLine{Tone: "fail", Text: "tests failed: 2 of 40"}, "", true},
		{"the worker's refusal", factory.LogLine{Tone: "fail", Text: factory.RefusedLine + "the day rail is $1"}, "", false},
		{"the recorded failure", factory.LogLine{Tone: "fail", Text: "Budget reached: $5."}, "Budget reached: $5.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			tc.line.At = time.Now().Add(-time.Minute)
			it, err := st.Create(factory.Item{Title: "started", State: factory.StateRunning,
				Stream: &factory.Stream{Started: time.Now(), Log: []factory.LogLine{tc.line}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Update(it.ID, func(it *factory.Item) error {
				it.State = factory.StateNew
				if tc.failure != "" {
					it.Failure = &factory.Failure{Detail: tc.failure}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			got, err := st.Get(it.ID)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(got.Stream.Log); (n == 2) != tc.added {
				t.Fatalf("log = %+v, want a fallback line added: %t", got.Stream.Log, tc.added)
			}
		})
	}
}
