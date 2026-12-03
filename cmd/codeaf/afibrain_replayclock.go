package main

import (
	"bufio"
	"context"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/guard"
)

// THE REPLAY CLOCK. With CODEAF_AFI_REPLAY the brain lives on the fixture's
// time, not the wall's: virtual time starts at the fixture's first line and
// runs CODEAF_AFI_REPLAY_SPEED virtual seconds per real second (default
// 3600, an hour a second, so the Dot week plays in under three minutes).
// The runner steps at every line's time, the way run.RunReplay does, so a
// signal is never days old when it is first seen, and time stops at the
// last line. The store, the brain and the runner all read this clock;
// afi.brain.status reports it as replayAt.

const (
	afiReplaySpeedEnv     = "CODEAF_AFI_REPLAY_SPEED"
	afiReplaySpeedDefault = 3600
)

// afiReplaySpeed reads CODEAF_AFI_REPLAY_SPEED; anything but a positive
// number is the default.
func afiReplaySpeed(getenv func(string) string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(getenv(afiReplaySpeedEnv)), 64)
	if err != nil || v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return afiReplaySpeedDefault
	}
	return v
}

// afiReplayTimes reads the times a fixture steps at: its signal, check and
// oracle lines.
func afiReplayTimes(path string) ([]time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var l struct {
			T  string     `json:"t"`
			At *time.Time `json:"at"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.At == nil {
			continue
		}
		switch l.T {
		case "signal", "check", "oracle":
			out = append(out, *l.At)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// afiReplayClock is the fixture's virtual clock.
type afiReplayClock struct {
	times []time.Time
	speed float64
	real  func() time.Time
	// sleep waits d of real time; false when ctx ended first.
	sleep func(ctx context.Context, d time.Duration) bool

	mu       sync.Mutex
	start    time.Time // virtual time at realBase
	realBase time.Time
	end      time.Time
}

// newAfiReplayClock steps at each distinct time, in order, starting virtual
// time at the first, on the real clock.
func newAfiReplayClock(times []time.Time, speed float64, real func() time.Time) *afiReplayClock {
	sorted := append([]time.Time(nil), times...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Before(sorted[j]) })
	var uniq []time.Time
	for _, t := range sorted {
		if len(uniq) == 0 || !uniq[len(uniq)-1].Equal(t) {
			uniq = append(uniq, t)
		}
	}
	c := &afiReplayClock{times: uniq, speed: speed, real: real, sleep: afiSleep, realBase: real()}
	if len(uniq) > 0 {
		c.start, c.end = uniq[0], uniq[len(uniq)-1]
	}
	return c
}

// Now is the virtual time: the start plus real time elapsed times speed,
// never past the last line.
func (c *afiReplayClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.start.Add(time.Duration(float64(c.real().Sub(c.realBase)) * c.speed))
	if v.After(c.end) {
		return c.end
	}
	return v
}

// run steps at each fixture time in order, waiting the real time the
// virtual gap takes at speed, until the last line or ctx ends.
func (c *afiReplayClock) run(ctx context.Context, step func(ctx context.Context, now time.Time) (wire.StepResult, error)) {
	for _, at := range c.times {
		if gap := at.Sub(c.Now()); gap > 0 && !c.sleep(ctx, time.Duration(float64(gap)/c.speed)) {
			return
		}
		if ctx.Err() != nil {
			return
		}
		// Pin the clock to the line's time: rounding never leaves a step a
		// moment early, so the signals due at it are polled.
		func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.start, c.realBase = at, c.real()
		}()
		_, _ = step(ctx, at)
	}
}

func afiSleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// startAfiReplayClock walks the fixture in the background; the answer stops
// it and waits for the step in hand.
func startAfiReplayClock(rc *afiReplayClock, c afiClock) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	guard.Go("app/afi-replay-clock", func() {
		defer close(done)
		rc.run(ctx, func(ctx context.Context, now time.Time) (wire.StepResult, error) {
			c.Now = func() time.Time { return now }
			c.step(ctx)
			return wire.StepResult{}, nil
		})
	})
	return func() {
		cancel()
		<-done
	}
}
