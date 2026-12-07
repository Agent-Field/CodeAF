package api

import (
	"testing"
	"time"
)

func TestForecastOfNeedsFiveObservations(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	got := ForecastOf("run_timings", start, start.Add(time.Minute), []time.Duration{time.Hour, time.Hour})
	if !got.Estimate || got.Earliest != "" || got.Reason != AfiForecastNoHistory || got.Basis.N != 2 {
		t.Fatalf("thin history = %+v", got)
	}
}

func TestForecastOfReadsTheTenthToNinetiethPercentile(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var samples []time.Duration
	for m := 10; m <= 100; m += 10 {
		samples = append(samples, time.Duration(m)*time.Minute)
	}
	got := ForecastOf("run_timings", start, start.Add(5*time.Minute), samples)
	if !got.Estimate || got.Basis.Kind != "run_timings" || got.Basis.N != 10 {
		t.Fatalf("basis = %+v", got)
	}
	if got.Earliest != "2026-12-01T09:10:00Z" || got.Latest != "2026-12-01T10:30:00Z" {
		t.Errorf("range = %s .. %s", got.Earliest, got.Latest)
	}
	late := ForecastOf("run_timings", start, start.Add(3*time.Hour), samples)
	if late.Earliest != "2026-12-01T12:00:00Z" || late.Latest != late.Earliest {
		t.Errorf("an overdue run clamps to now: %+v", late)
	}
}
