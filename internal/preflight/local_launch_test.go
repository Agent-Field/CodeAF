package preflight

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/inventory"
)

// A computer that is busy can fail to START a probe (no file descriptor left for
// its pipe, no process slot, no memory) while it would have started it a moment
// later. The contract for that is the same one as for everything else in the look
// at this machine: the value is the one the one-after-another loop gave. A
// probe that was never started must not read as a tool with no version.

var errBusy = errors.New("fork/exec: resource temporarily unavailable")

// busyComputer wraps the real question so that the calls named in failures fail
// to launch (the child is never started) and every other call is the real one. It
// records each call in the order it began, and how many were running when it did.
type busyComputer struct {
	mu       sync.Mutex
	calls    []call
	running  int
	failures map[string]int // name -> how many of its first calls never launch; -1 = all
	seen     map[string]int
}

type call struct {
	name           string
	nth            int
	runningAtStart int
}

func (b *busyComputer) ask(name, path string) (string, error) {
	b.mu.Lock()
	if b.seen == nil {
		b.seen = map[string]int{}
	}
	b.seen[name]++
	nth := b.seen[name]
	b.calls = append(b.calls, call{name: name, nth: nth, runningAtStart: b.running})
	b.running++
	// A launch can only fail where there is a probe to launch.
	_, probed := inventory.DefaultProbes[name]
	fail := probed && (b.failures[name] == -1 || nth <= b.failures[name])
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.running--
		b.mu.Unlock()
	}()
	if fail {
		time.Sleep(5 * time.Millisecond) // long enough for the rest of the pool to be going
		return "", errBusy
	}
	return inventory.VersionOrLaunchError(name, path)
}

func (b *busyComputer) timesAsked(name string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seen[name]
}

// CONTRACT: probes that could not be started while the pool was running give,
// once retried, the value the serial loop gives on that machine, whichever and
// however many of them failed to start. Every kind of tool is in the fixture,
// and the values are also written out so the test is not only the code against
// itself.
func TestLocalForAnswersAsTheSerialLoopWhenSomeLaunchesFailUnderThePool(t *testing.T) {
	dir, inv := mixedFixture(t)
	want := serialLocalFor(inv, dir)
	for _, failing := range [][]string{
		{"psql"},
		{"node", "npm", "pnpm", "go", "git", "python", "python3", "psql", "redis-server", "jq"}, // everything that is here
		{"node", "psql", "redis-server"},
		{"jq", "git", "python"}, // outside the table, failing, silent
	} {
		b := &busyComputer{failures: map[string]int{}}
		for _, name := range failing {
			b.failures[name] = 1
		}
		got := localFor(inv, dir, b.ask)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("launches of %v failed under the pool:\n%+v\nserial:\n%+v", failing, got, want)
		}
		for _, name := range failing {
			// A tool that is here and has a probe is asked twice, once at the
			// pool and once alone; one with no probe has no launch to fail.
			_, probed := inventory.DefaultProbes[name]
			_, here := want.Tools[name]
			if probed && here && b.timesAsked(name) != 2 {
				t.Fatalf("%s was asked %d times, want 2 (the pool, then alone)", name, b.timesAsked(name))
			}
		}
		if a, c := Check(inv, got), Check(inv, want); !reflect.DeepEqual(a, c) {
			t.Fatalf("report after retries:\n%+v\nserial:\n%+v", a, c)
		}
	}
	// The same fixture's values, written down: the PostgreSQL service is still
	// the version the machine has, which is what a major-version check reads.
	b := &busyComputer{failures: map[string]int{"psql": 1, "node": 1}}
	got := localFor(inv, dir, b.ask)
	if got.Tools["psql"] != "psql (PostgreSQL) 16.2" || got.Services["psql"] != "psql (PostgreSQL) 16.2" || got.Tools["node"] != "v22.1.0" {
		t.Fatalf("a launch that failed once lost its version: tools %+v services %+v", got.Tools, got.Services)
	}
}

// CONTRACT: the retries are one after another and begin only when the pool has
// finished, so they never add to the load that made the launch fail.
func TestLocalForAsksAgainOnlyAfterThePoolAndOneAtATime(t *testing.T) {
	scripts := map[string]string{}
	for _, name := range []string{"node", "npm", "pnpm", "yarn", "python", "python3", "pip", "go", "cargo", "rustc", "git", "psql", "ruby", "uv", "bun"} {
		scripts[name] = "echo 1.0"
	}
	dir := fakeTools(t, scripts)
	b := &busyComputer{failures: map[string]int{"node": 1, "npm": 1, "pnpm": 1, "yarn": 1, "python": 1, "python3": 1, "pip": 1, "go": 1, "cargo": 1, "git": 1, "psql": 1}}
	got := localFor(inventory.Inventory{}, dir, b.ask)
	for name := range scripts {
		if got.Tools[name] != "1.0" {
			t.Fatalf("%s = %q after its launch was retried, tools %+v", name, got.Tools[name], got.Tools)
		}
	}
	first := 0
	for _, c := range b.calls {
		if c.nth == 1 {
			first++
		}
	}
	if first != len(scripts) {
		t.Fatalf("%d first questions for %d tools", first, len(scripts))
	}
	for i, c := range b.calls {
		if c.nth != 2 {
			if i >= first {
				t.Fatalf("question %d is a first one, after a retry had begun: %+v", i, b.calls)
			}
			continue
		}
		if i < first {
			t.Fatalf("a retry of %s began before the pool had asked every name: %+v", c.name, b.calls)
		}
		if c.runningAtStart != 0 {
			t.Fatalf("a retry of %s began while %d others were still running", c.name, c.runningAtStart)
		}
	}
}

// CONTRACT: a launch that fails every time still ends the way it did before: the
// tool is present with no version, asked once alone after the pool and no more.
// What the serial loop does with a launch it cannot make is the same.
func TestLocalForLeavesAToolWithNoVersionWhenItCannotBeStartedEither(t *testing.T) {
	dir := fakeTools(t, map[string]string{"node": "echo v22.1.0", "npm": "echo 10.2.0", "git": "echo git version 2.45.0"})
	b := &busyComputer{failures: map[string]int{"npm": -1}}
	got := localFor(inventory.Inventory{}, dir, b.ask)
	if v, ok := got.Tools["npm"]; !ok || v != "" {
		t.Fatalf("npm = %q (present %v), want present with no version", v, ok)
	}
	if got.Tools["node"] != "v22.1.0" || got.Tools["git"] != "git version 2.45.0" {
		t.Fatalf("one tool that could not start changed the others: %+v", got.Tools)
	}
	if n := b.timesAsked("npm"); n != 2 {
		t.Fatalf("npm was asked %d times, want 2", n)
	}
	if n := b.timesAsked("node"); n != 1 {
		t.Fatalf("node was asked %d times, want once: a tool that answered is never asked again", n)
	}
}

// CONTRACT, with a launch that really cannot happen: a program the kernel cannot
// start (its interpreter is not there) is present with no version, as the serial
// loop has it, and is asked again once, alone. Nothing about it can differ from
// the oracle.
func TestLocalForWithAProgramThatCannotBeStartedIsTheSerialValue(t *testing.T) {
	dir := fakeTools(t, map[string]string{"node": "echo v22.1.0", "git": "echo git version 2.45.0"})
	if err := os.WriteFile(filepath.Join(dir, "npm"), []byte("#!/nonexistent/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	inv := inventory.Inventory{Tools: []inventory.Tool{{Name: "npm"}, {Name: "node"}}}
	var asks atomic.Int32
	count := func(name, path string) (string, error) {
		if name == "npm" {
			asks.Add(1)
		}
		return inventory.VersionOrLaunchError(name, path)
	}
	got := localFor(inv, dir, count)
	if want := serialLocalFor(inv, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("together:\n%+v\nserial:\n%+v", got, want)
	}
	if v, ok := got.Tools["npm"]; !ok || v != "" {
		t.Fatalf("npm = %q (present %v), want present with no version", v, ok)
	}
	if n := asks.Load(); n != 2 {
		t.Fatalf("a program the kernel cannot start was asked %d times, want 2", n)
	}
}

// CONTRACT: a tool's own ending is an answer and is never asked again: failing,
// printing nothing, and (the costly one) hanging until the probe's own deadline,
// which must still cost the arrival one deadline and not two.
func TestLocalForNeverAsksAgainAToolThatAnswered(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the probe's own five-second deadline")
	}
	dir := fakeTools(t, map[string]string{
		"git":  "echo git version 2.45.0; exit 1", // answers, then fails
		"yarn": "exec sleep 20",                   // the deadline kills it
		"pip":  "exit 0",                          // says nothing
		"node": "echo v22.1.0",
	})
	var mu sync.Mutex
	asked := map[string]int{}
	count := func(name, path string) (string, error) {
		mu.Lock()
		asked[name]++
		mu.Unlock()
		return inventory.VersionOrLaunchError(name, path)
	}
	start := time.Now()
	got := localFor(inventory.Inventory{}, dir, count)
	took := time.Since(start)
	for _, name := range []string{"git", "yarn", "pip", "node"} {
		if asked[name] != 1 {
			t.Fatalf("%s was asked %d times, want once", name, asked[name])
		}
	}
	if v, ok := got.Tools["yarn"]; !ok || v != "" {
		t.Fatalf("a hung tool must count as present with no version, got %q, present %v", v, ok)
	}
	if got.Tools["node"] != "v22.1.0" || got.Tools["git"] != "" || got.Tools["pip"] != "" {
		t.Fatalf("tools = %+v", got.Tools)
	}
	if took > 9*time.Second {
		t.Fatalf("a hung tool cost %v, more than one deadline", took)
	}
}

// CONTRACT (the pool beneath LocalFor, with no process in it): a lookup that is
// not launched is asked again, once, by itself, and the answer replaces the
// first; a fault in the first round is raised without asking anything again.
func TestLookUpAsksAgainWhatNeverLaunched(t *testing.T) {
	var first, second atomic.Int32
	got := lookUp([]string{"a", "b", "c"}, func(name string) sighting {
		if name != "b" {
			first.Add(1)
			return sighting{ok: true, version: "v" + name}
		}
		if second.Add(1) == 1 {
			return sighting{ok: true, unlaunched: true}
		}
		return sighting{ok: true, version: "vb"}
	})
	want := []sighting{{ok: true, version: "va"}, {ok: true, version: "vb"}, {ok: true, version: "vc"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if second.Load() != 2 || first.Load() != 2 {
		t.Fatalf("b asked %d times, the rest %d times in all", second.Load(), first.Load())
	}

	var asks atomic.Int32
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recovered %v, want the lookup's own fault", r)
			}
		}()
		lookUp([]string{"a", "b"}, func(name string) sighting {
			asks.Add(1)
			if name == "b" {
				panic("boom")
			}
			return sighting{ok: true, unlaunched: true}
		})
		t.Fatal("a fault in a lookup was swallowed")
	}()
	if n := asks.Load(); n != 2 {
		t.Fatalf("%d questions asked, want 2: nothing is asked again once a lookup has faulted", n)
	}
}
