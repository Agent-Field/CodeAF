package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// THE REPLAY CLOCK WALKS THE FIXTURE'S DAYS: virtual time runs at speed
// from the first line, the runner steps at every line's time (so nothing is
// days old when it is first seen), and time stops at the last line.
func TestAfiReplayClockStepsAtEachFixtureTime(t *testing.T) {
	t0 := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	times := []time.Time{t0.Add(time.Hour), t0, t0.Add(25 * time.Hour), t0.Add(time.Hour)} // out of order, with a repeat
	real := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var slept []time.Duration
	c := newAfiReplayClock(times, 3600, func() time.Time { return real })
	c.sleep = func(ctx context.Context, d time.Duration) bool {
		slept = append(slept, d)
		real = real.Add(d)
		return true
	}
	if got := c.Now(); !got.Equal(t0) {
		t.Fatalf("starts at %v, want the first line %v", got, t0)
	}
	var stepped []time.Time
	c.run(context.Background(), func(_ context.Context, now time.Time) (wire.StepResult, error) {
		if !c.Now().Equal(now) {
			t.Errorf("stepped at %v while the clock says %v", now, c.Now())
		}
		stepped = append(stepped, now)
		return wire.StepResult{}, nil
	})
	want := []time.Time{t0, t0.Add(time.Hour), t0.Add(25 * time.Hour)}
	if len(stepped) != len(want) {
		t.Fatalf("stepped at %v, want %v", stepped, want)
	}
	for i := range want {
		if !stepped[i].Equal(want[i]) {
			t.Fatalf("stepped at %v, want %v", stepped, want)
		}
	}
	if len(slept) != 2 || slept[0] != time.Second || slept[1] != 24*time.Second {
		t.Fatalf("slept %v, want 1s and 24s at 3600 virtual seconds a second", slept)
	}
	real = real.Add(time.Hour)
	if !c.Now().Equal(t0.Add(25 * time.Hour)) {
		t.Fatalf("after the last line the clock says %v, want it stopped there", c.Now())
	}
}

func TestAfiReplaySpeed(t *testing.T) {
	for in, want := range map[string]float64{"": 3600, "1000": 1000, "0": 3600, "-5": 3600, "fast": 3600, "86400": 86400} {
		if got := afiReplaySpeed(func(string) string { return in }); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// IN REPLAY THE HOST'S CLOCK IS THE FIXTURE'S: every step and the store run
// on virtual time, and the brain is told it is a replay.
func TestAfiHostReplayRunsOnTheFixtureClock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "week.jsonl")
	fixture := `{"t":"signal","at":"2026-11-24T09:00:00-05:00","signal":{"source":"gmail","externalId":"a"}}
{"t":"check","at":"2026-11-27T09:00:00-05:00","name":"later","expect":{}}
`
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	var got AfiDeps
	var mu sync.Mutex
	var nows []time.Time
	runner := stepFunc(func(_ context.Context, _ ab.Scope, now time.Time) (wire.StepResult, error) {
		mu.Lock()
		nows = append(nows, now)
		mu.Unlock()
		return wire.StepResult{}, nil
	})
	useAfiFactories(t,
		func(d AfiDeps) (wire.Brain, wire.HomeWriter) { got = d; return hostBrain{}, nil },
		func(AfiDeps, wire.HomeWriter) (wire.Runner, wire.Meter) { return runner, hostMeter{} })
	env := map[string]string{afiReplayEnv: path, afiReplaySpeedEnv: "3000000"}
	h, err := startAfiHost(afiTestOptions(t, env, afiNoGoogle))
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	afiWaitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(nows) == 2 })
	first := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	if !nows[0].Equal(first) || !nows[1].Equal(first.Add(72*time.Hour)) {
		t.Fatalf("stepped at %v", nows)
	}
	if !got.Replay || !got.Now().Equal(first.Add(72*time.Hour)) || !h.store.Now().Equal(got.Now()) {
		t.Fatalf("replay %v, brain clock %v, store clock %v", got.Replay, got.Now(), h.store.Now())
	}
}

type stepFunc func(context.Context, ab.Scope, time.Time) (wire.StepResult, error)

func (f stepFunc) Step(ctx context.Context, s ab.Scope, now time.Time) (wire.StepResult, error) {
	return f(ctx, s, now)
}
func (stepFunc) Backfill(context.Context, ab.Scope, string, int, time.Time) (wire.Backfill, error) {
	return wire.Backfill{}, nil
}
