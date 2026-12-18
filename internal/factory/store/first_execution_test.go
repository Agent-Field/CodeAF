package store

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestFirstExecutionSurvivesRestart(t *testing.T) {
	st := open(t)
	start := time.Date(2026, 12, 16, 19, 32, 13, 0, time.UTC)
	it, err := st.Create(factory.Item{Title: "Northwind #4", State: factory.StateQueued, Stream: &factory.Stream{Started: start.Add(-time.Hour)}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want time.Time) {
		t.Helper()
		saved, err := st.GetSaved(it.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !saved.FirstExecutedAt.Equal(want) {
			t.Fatalf("first execution %s, want %s", saved.FirstExecutedAt, want)
		}
	}
	check(time.Time{})
	for _, when := range []time.Time{start, start.Add(time.Hour)} {
		if err := st.Update(it.ID, func(x *factory.Item) error {
			x.Stream = &factory.Stream{Started: when.Add(-time.Minute), Phases: []factory.Phase{{Name: "plan", Started: when}}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		check(start)
		if err := st.Update(it.ID, func(x *factory.Item) error { x.Stream = nil; return nil }); err != nil {
			t.Fatal(err)
		}
		check(start)
	}
}
