package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestLikelyNextListsOnlyRangedAsksSoonestFirst(t *testing.T) {
	running := []api.AfiGlanceTask{
		{ID: "a", AsksBy: &api.AfiForecast{Estimate: true, Earliest: "2026-12-01T10:00:00Z"}},
		{ID: "b", AsksBy: &api.AfiForecast{Estimate: true, Reason: api.AfiForecastNoHistory}},
		{ID: "c", AsksBy: &api.AfiForecast{Estimate: true, Earliest: "2026-12-01T09:30:00Z"}},
		{ID: "d"},
	}
	got := likelyNext(running)
	if len(got) != 2 || got[0].ID != "c" || got[1].ID != "a" {
		t.Fatalf("likelyNext = %+v", got)
	}
}
