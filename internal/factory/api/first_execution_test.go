package api

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"testing"
	"time"
)

func TestFirstExecutionRoundTrip(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 19, 32, 13, 0, time.UTC)
	it := factory.Item{ID: 33, Stream: &factory.Stream{Started: t0.Add(-time.Hour), Phases: []factory.Phase{{Name: "plan", Started: t0.Add(time.Minute), Rounds: []factory.RoundLine{{Round: 1, Started: t0}}}}}}
	j := FromItem(it)
	if !j.FirstExecutedAt.Equal(t0) || !ToItem(j).FirstExecutedAt.Equal(t0) {
		t.Fatal("lost first execution")
	}
}
