package preflight

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/inventory"
)

// The look at this computer's tools has one contract: the value it returns is
// the value the one-after-another loop returned (serialLocalFor, the oracle in
// local_oracle_test.go), only sooner. Each test below names the part of that
// contract it holds.

// mixedFixture is a folder of fake tools that answer at different speeds, some
// of which fail or say nothing, with an inventory that names some of them twice
// (once in the probe table, once as a tool the chat used) and some the probe
// table has never heard of.
func mixedFixture(t *testing.T) (string, inventory.Inventory) {
	dir := fakeTools(t, map[string]string{
		"node":         "sleep 0.3; echo v22.1.0; echo a-second-line",
		"npm":          "echo 10.2.0",
		"pnpm":         "sleep 0.5; echo 9.0.0",
		"go":           `echo "go version go1.26.0 linux/amd64"`,
		"git":          "echo git version 2.45.0; exit 1", // answers, then fails: no version
		"python":       "exit 0",                          // present, says nothing
		"python3":      `echo "Python 3.13.1"`,
		"psql":         `echo "psql (PostgreSQL) 16.2"`,
		"redis-server": `echo "Redis server v=7.2.4"`,
		"jq":           "echo jq-1.7", // not in the probe table: found, never asked
	})
	// A directory and a file nobody may run are not tools.
	if err := os.Mkdir(filepath.Join(dir, "bun"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cargo"), []byte("#!/bin/sh\necho 1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inv := inventory.Inventory{
		Platform: inventory.Platform{OS: "linux", Arch: "amd64"},
		Tools: []inventory.Tool{
			{Name: "node", VersionString: "v20.0.0"},
			{Name: "jq", VersionString: "1.6"},
			{Name: "git", VersionString: "2.40.0"},
			{Name: "setupdemo", VersionString: "1"}, // on no path
			{Name: "cargo", VersionString: "1.80.0"},
		},
		Services: []inventory.Service{
			{Name: "redis-server", Version: "7.0.0"},
			{Name: "psql", Version: "15.1"},
			{Name: "nginx", Version: "1.25"}, // not here
		},
	}
	return dir, inv
}

// CONTRACT: the Capabilities value is the one the serial loop gave, for every
// kind of tool: slow, failing, silent, outside the table, named twice, absent,
// not runnable. The literal values are what a person reading the fixture
// expects, so the test does not only compare the code with itself.
func TestLocalForIsTheSerialValueOnAMixedFixture(t *testing.T) {
	dir, inv := mixedFixture(t)
	want := serialLocalFor(inv, dir)
	got := LocalFor(inv, dir)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("together:\n%+v\nserial:\n%+v", got, want)
	}
	tools := map[string]string{
		"node": "v22.1.0", "npm": "10.2.0", "pnpm": "9.0.0", "go": "go version go1.26.0 linux/amd64",
		"git": "", "python": "", "python3": "Python 3.13.1", "psql": "psql (PostgreSQL) 16.2",
		"redis-server": "Redis server v=7.2.4", "jq": "",
	}
	if !reflect.DeepEqual(got.Tools, tools) {
		t.Fatalf("tools = %+v, want %+v", got.Tools, tools)
	}
	services := map[string]string{"psql": "psql (PostgreSQL) 16.2", "redis-server": "Redis server v=7.2.4"}
	if !reflect.DeepEqual(got.Services, services) {
		t.Fatalf("services = %+v, want %+v", got.Services, services)
	}
	// And so is everything built from it: every finding, in inventory order.
	if a, b := Check(inv, got), Check(inv, want); !reflect.DeepEqual(a, b) {
		t.Fatalf("report together:\n%+v\nserial:\n%+v", a, b)
	}
}

// CONTRACT: a tool named by both the probe table and the inventory is asked
// once, not twice, and what it answered is still what the value holds.
func TestLocalForAsksEachNameOnce(t *testing.T) {
	calls := t.TempDir()
	dir := fakeTools(t, map[string]string{
		"node": fmt.Sprintf("echo called >> %q; echo v22.1.0", filepath.Join(calls, "node")),
		"npm":  fmt.Sprintf("echo called >> %q; echo 10.2.0", filepath.Join(calls, "npm")),
	})
	inv := inventory.Inventory{
		Tools:    []inventory.Tool{{Name: "node"}, {Name: "node"}, {Name: "npm"}},
		Services: []inventory.Service{{Name: "npm"}},
	}
	got := LocalFor(inv, dir)
	if got.Tools["node"] != "v22.1.0" || got.Tools["npm"] != "10.2.0" {
		t.Fatalf("tools = %+v", got.Tools)
	}
	for _, name := range []string{"node", "npm"} {
		raw, err := os.ReadFile(filepath.Join(calls, name))
		if err != nil || strings.Count(string(raw), "called") != 1 {
			t.Fatalf("%s was asked %d times (err %v), want once", name, strings.Count(string(raw), "called"), err)
		}
	}
}

// CONTRACT: the probes really do run together. Three tools each wait, for at
// most four seconds, until all three are running; one asked after another could
// never see the others and answers "alone". There is no stopwatch in it.
func TestLocalForRunsItsProbesTogether(t *testing.T) {
	marks := t.TempDir()
	rendezvous := fmt.Sprintf(`m=%q
: > "$m/up.${0##*/}"
i=0
while [ "$(ls "$m" | grep -c '^up\.')" -lt 3 ] && [ $i -lt 80 ]; do sleep 0.05; i=$((i+1)); done
if [ "$(ls "$m" | grep -c '^up\.')" -ge 3 ]; then echo together; else echo alone; fi`, marks)
	dir := fakeTools(t, map[string]string{"node": rendezvous, "npm": rendezvous, "yarn": rendezvous})
	got := LocalFor(inventory.Inventory{}, dir)
	for _, name := range []string{"node", "npm", "yarn"} {
		if got.Tools[name] != "together" {
			t.Fatalf("%s answered %q: the probes were asked one after another, tools = %+v", name, got.Tools[name], got.Tools)
		}
	}
}

// CONTRACT: a tool that never answers still ends the way it did: its own
// five-second deadline kills it, it counts as present with no version, and
// everything else is as the serial loop had it. The tool would end by itself
// after twenty seconds, so a probe that no longer ends at its deadline is the
// one that takes that long. Both run at once so the test costs one deadline,
// not two.
func TestLocalForHungToolEndsAsItDid(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the probe's own five-second deadline")
	}
	dir := fakeTools(t, map[string]string{
		"node": "echo v22.1.0",
		"yarn": "exec sleep 20", // the process that is killed is the one holding the pipe
		"npm":  "sleep 0.2; echo 10.2.0",
	})
	inv := inventory.Inventory{Tools: []inventory.Tool{{Name: "node"}}}
	var serial, together Capabilities
	var serialTook, togetherTook time.Duration
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		start := time.Now()
		serial = serialLocalFor(inv, dir)
		serialTook = time.Since(start)
	}()
	go func() {
		defer wg.Done()
		start := time.Now()
		together = LocalFor(inv, dir)
		togetherTook = time.Since(start)
	}()
	wg.Wait()
	if !reflect.DeepEqual(together, serial) {
		t.Fatalf("together:\n%+v\nserial:\n%+v", together, serial)
	}
	if v, ok := together.Tools["yarn"]; !ok || v != "" {
		t.Fatalf("a hung tool must count as present with no version, got %q, present %v", v, ok)
	}
	if together.Tools["node"] != "v22.1.0" || together.Tools["npm"] != "10.2.0" {
		t.Fatalf("a hung tool held the others back: %+v", together.Tools)
	}
	if togetherTook > 12*time.Second || serialTook > 12*time.Second {
		t.Fatalf("a hung tool ran past its deadline: together %v, serial %v", togetherTook, serialTook)
	}
}

// CONTRACT (the pool beneath LocalFor, with no process in it): the answers come
// back by name whatever order they finished in, no more than probeParallel are
// asked at once and that many are when there is work, and a fault in one is
// raised in the caller after every other lookup has finished.
func TestLookUpAnswersByNameWhateverFinishesFirst(t *testing.T) {
	names := make([]string, 40)
	for i := range names {
		names[i] = fmt.Sprintf("tool%02d", i)
	}
	// Later names answer sooner.
	got := lookUp(names, func(name string) sighting {
		var n int
		fmt.Sscanf(name, "tool%d", &n)
		time.Sleep(time.Duration(len(names)-n) * 200 * time.Microsecond)
		return sighting{ok: n%3 != 0, version: "v" + name}
	})
	for i, name := range names {
		if want := (sighting{ok: i%3 != 0, version: "v" + name}); got[i] != want {
			t.Fatalf("answer %d (%s) = %+v, want %+v", i, name, got[i], want)
		}
	}
}

func TestLookUpNeverAsksMoreThanTheBoundAtOnce(t *testing.T) {
	names := make([]string, probeParallel*3)
	for i := range names {
		names[i] = fmt.Sprint("tool", i)
	}
	var running, most atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	letGo := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letGo)
	done := make(chan []sighting)
	go func() {
		done <- lookUp(names, func(string) sighting {
			n := running.Add(1)
			for {
				m := most.Load()
				if n <= m || most.CompareAndSwap(m, n) {
					break
				}
			}
			<-release
			running.Add(-1)
			return sighting{ok: true}
		})
	}()
	deadline := time.Now().Add(10 * time.Second)
	for running.Load() < probeParallel {
		if time.Now().After(deadline) {
			t.Fatalf("only %d lookups started with %d names waiting; the pool does not use its bound", running.Load(), len(names))
		}
		time.Sleep(time.Millisecond)
	}
	// A ninth never starts while eight hold: it can only be seen late, never early.
	time.Sleep(50 * time.Millisecond)
	if n := running.Load(); n != probeParallel {
		t.Fatalf("%d lookups running at once, the bound is %d", n, probeParallel)
	}
	letGo()
	if got := <-done; len(got) != len(names) {
		t.Fatalf("answers = %d, want %d", len(got), len(names))
	}
	if m := most.Load(); m != probeParallel {
		t.Fatalf("at most %d ran at once, want exactly the bound %d", m, probeParallel)
	}
}

func TestLookUpRaisesAFaultInTheCallerAfterTheOthersEnd(t *testing.T) {
	var finished atomic.Int32
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recovered %v, want the lookup's own fault", r)
			}
		}()
		lookUp([]string{"a", "b", "c", "d"}, func(name string) sighting {
			defer finished.Add(1)
			if name == "b" {
				panic("boom")
			}
			time.Sleep(20 * time.Millisecond)
			return sighting{ok: true}
		})
		t.Fatal("a fault in a lookup was swallowed")
	}()
	if n := finished.Load(); n != 4 {
		t.Fatalf("%d of 4 lookups had ended when the fault was raised", n)
	}
}

func TestDistinctKeepsTheFirstOfEachName(t *testing.T) {
	got := distinct([]string{"node", "git", "node", "jq", "git", "node"})
	if want := []string{"node", "git", "jq"}; !slices.Equal(got, want) {
		t.Fatalf("distinct = %v, want %v", got, want)
	}
}
