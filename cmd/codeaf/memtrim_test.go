package main

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
)

// A BURST OF WORK LEAVES THE HEAP WITH MEMORY IT WILL NOT NEED AGAIN FOR HOURS:
// the collector is set to wait for five times the live heap, and the runtime
// hands pages back to the system only slowly. The trimmer gives them back once
// the held-but-unused share is large, and no more often than its cooldown.
func TestHeapTrimmerReturnsOnlyAnExcessAndOnlyOncePerCooldown(t *testing.T) {
	const mib = 1 << 20
	clock := time.Unix(1000, 0)
	var reading heapReading
	trims := 0
	tr := &heapTrimmer{
		read: func() heapReading { return reading },
		free: func() { trims++ },
		now:  func() time.Time { return clock },
	}
	step := func(live, held uint64) {
		reading = heapReading{Live: live * mib, Held: held * mib}
		tr.step()
	}

	step(60, 100) // 40 MiB over what is live: not worth a collection
	if trims != 0 {
		t.Fatalf("trimmed %d times for a small excess", trims)
	}
	step(60, 400) // 340 MiB over
	if trims != 1 {
		t.Fatalf("trimmed %d times for a large excess, want 1", trims)
	}
	step(60, 400)
	if trims != 1 {
		t.Fatalf("trimmed again inside the cooldown (%d)", trims)
	}
	clock = clock.Add(heapTrimCooldown)
	step(60, 400)
	if trims != 2 {
		t.Fatalf("did not trim after the cooldown (%d)", trims)
	}
	clock = clock.Add(heapTrimCooldown)
	step(400, 600) // a big live heap carries proportionally more
	if trims != 2 {
		t.Fatalf("trimmed a heap whose excess is under half its live size (%d)", trims)
	}
}

// THE COLLECTOR WAITS FOR A FIXED NUMBER OF BYTES OF GARBAGE, NOT FOR A MULTIPLE
// OF THE LIVE HEAP. A multiple is generous for a small heap and ruinous for a
// large one: five times 120 MiB is 600 MiB of garbage the process holds, and on
// a system that takes freed pages back lazily the resident set shows all of it.
// The percent follows the live heap so the headroom stays about the same.
func TestHeapGovernorKeepsTheHeadroomNearlyConstant(t *testing.T) {
	const mib = 1 << 20
	for _, tc := range []struct {
		live uint64
		want int
	}{
		{0, heapGCMax},
		{5, heapGCMax}, // a small heap keeps the surface's generous multiple
		{80, 40},
		{200, 16},
		{4000, heapGCMin},
	} {
		if got := heapGCPercent(tc.live * mib); got != tc.want {
			t.Errorf("heapGCPercent(%d MiB) = %d, want %d", tc.live, got, tc.want)
		}
	}

	var set []int
	tr := &heapTrimmer{
		read:    func() heapReading { return heapReading{Live: 80 * mib} },
		free:    func() {},
		now:     time.Now,
		percent: func(p int) { set = append(set, p) },
	}
	tr.step()
	tr.step() // the same live heap does not set it again
	if len(set) != 1 || set[0] != 40 {
		t.Fatalf("percent set %v, want [40] once", set)
	}
	tr.read = func() heapReading { return heapReading{Live: 84 * mib} } // 38: within a fifth of 40
	tr.step()
	if len(set) != 1 {
		t.Fatalf("a small move of the live heap set the percent again: %v", set)
	}
	tr.read = func() heapReading { return heapReading{Live: 200 * mib} }
	tr.step()
	if len(set) != 2 || set[1] != 16 {
		t.Fatalf("percent set %v, want a second setting of 16", set)
	}
}

func TestSettleHeapReleasesFreePagesAtTheFloorOnce(t *testing.T) {
	const floor = 8 << 20
	for _, tc := range []struct {
		name      string
		freeBytes uint64
		wantFrees int
	}{
		{"above the floor", 40 << 20, 1},
		{"at the floor", floor, 1},
		{"one byte below the floor", floor - 1, 0},
		{"no free pages", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settle := make(chan time.Time, 2)
			settle <- time.Time{}
			settle <- time.Time{}
			reads, frees := 0, 0
			settleHeap(t.Context(), settle, func() uint64 {
				reads++
				return tc.freeBytes
			}, func() { frees++ })
			if reads != 1 || frees != tc.wantFrees {
				t.Fatalf("read %d times and freed %d times, want 1 read and %d frees", reads, frees, tc.wantFrees)
			}
		})
	}
}

func TestSettleHeapSkipsPendingAndExpiredTimersOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(timer <-chan time.Time) {
		settleHeap(ctx, timer, func() uint64 {
			t.Error("read the heap after the process was leaving")
			return heapSettleFloor
		}, func() { t.Error("collected after the process was leaving") })
	}
	check(make(chan time.Time))
	// Repeat with both select branches ready so the timer branch is exercised.
	for range 32 {
		expired := make(chan time.Time, 1)
		expired <- time.Time{}
		check(expired)
	}
}

func TestSettleHeapChecksForCancellationAfterReading(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	timer := make(chan time.Time, 1)
	timer <- time.Time{}
	settleHeap(ctx, timer, func() uint64 {
		cancel()
		return heapSettleFloor
	}, func() { t.Error("collected after cancellation during the sample") })
}

func TestSettleHeapClockReadinessFollowsRecovery(t *testing.T) {
	root := t.TempDir()
	store, err := automation.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a, err := store.Create(automation.Automation{
		Title: "check the report", Schedule: automation.Schedule{Every: "1h", Zone: "UTC"},
		Action: automation.Action{Do: "check the report"}, Workspace: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.QueueNow(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Start(run.ID); err != nil {
		t.Fatal(err)
	}

	ready := 0
	clock := &automation.Clock{
		Store: store, Presence: automation.NewPresence(root), Runner: automation.WithLooks{},
		Orphaned: func() bool { return true },
		OnReady: func() {
			ready++
			got, err := store.Run(run.ID)
			if err != nil || got.Line != automation.LineClosed || !automation.Held(root) {
				t.Errorf("clock reported ready before taking the lock and finishing recovery: run = %+v, err = %v", got, err)
			}
		},
	}
	if err := clock.Run(t.Context()); err != nil || ready != 1 || automation.Held(root) {
		t.Fatalf("clock did not become ready once and then release its lock: ready = %d, err = %v", ready, err)
	}
}
