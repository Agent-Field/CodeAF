package preflight

import (
	"os"
	"os/exec"
	"runtime"
	"sync"

	"github.com/Agent-Field/codeaf/internal/inventory"
)

// serviceBinaries are the tools that also count as an available service.
var serviceBinaries = []string{"postgres", "psql", "mysqld", "redis-server"}

// probeParallel is the most version probes a look at the machine keeps running
// at once. A probe is a child process; the bound is what keeps a computer with
// many tools installed from being handed a burst of them in one breath, and a
// handful of hung ones from holding the rest back for each of their five
// seconds in turn.
const probeParallel = 8

// Local gathers the capabilities of this machine for the tools the probe table
// knows.
func Local() Capabilities { return LocalFor(inventory.Inventory{}, os.Getenv("PATH")) }

// versionAsker asks the binary at path for its version. The error is non-nil
// only when the question could not be put at all, because the child process
// never started ([inventory.VersionOrLaunchError] is the real one).
type versionAsker func(name, path string) (string, error)

// LocalFor is Local that also looks for every tool and service the inventory
// names, so a tool outside the probe table is found when it is really there,
// and looks on pathList rather than the process's own PATH.
//
// THE PROBES RUN TOGETHER, THE ANSWER IS THE SAME ONE. Each tool's version is a
// child process of its own, and on a computer with many tools (a Windows-side
// pnpm, rustc, pip, a pyenv shim) they added up to seconds when asked one
// after another, which is the whole time a moved chat waits to arrive. They are
// asked at most [probeParallel] at a time, each name once, and the value is
// built here afterwards from the answers by name, so it cannot depend on which
// finished first. A probe that could not even be started while the others were
// running (the computer was briefly out of file descriptors or processes) is
// asked again by itself once they have ended, so being busy never turns a tool
// into one with no version.
func LocalFor(inv inventory.Inventory, pathList string) Capabilities {
	return localFor(inv, pathList, inventory.VersionOrLaunchError)
}

// localFor is LocalFor with the question put by ask, so a test can make a launch
// fail the way a busy computer does.
func localFor(inv inventory.Inventory, pathList string, ask versionAsker) Capabilities {
	c := Capabilities{
		Platform: Platform{OS: runtime.GOOS, Arch: runtime.GOARCH},
		Tools:    map[string]string{},
		Services: map[string]string{},
		GPU:      localGPU(),
	}
	names := distinct(lookupNames(inv))
	for i, found := range lookUp(names, func(name string) sighting { return onPath(name, pathList, ask) }) {
		if found.ok {
			c.Tools[names[i]] = found.version
		}
	}
	for _, name := range append(serviceBinaries, serviceNames(inv)...) {
		if v, ok := c.Tools[name]; ok {
			c.Services[name] = v
		}
	}
	return c
}

// sighting is what one name came to: whether it is on the path, and the version
// line it printed ("" when it has no probe or does not answer). unlaunched marks
// a version that is "" only because the probe never got to run; it is what
// [lookUp] asks again, and no caller reads it afterwards.
type sighting struct {
	ok         bool
	version    string
	unlaunched bool
}

// onPath finds one name on pathList and asks the binary it found for its version.
func onPath(name, pathList string, ask versionAsker) sighting {
	path, ok := inventory.Resolve(name, pathList)
	if !ok {
		return sighting{}
	}
	version, err := ask(name, path)
	return sighting{ok: true, version: version, unlaunched: err != nil}
}

// lookUp runs ask for each name, at most [probeParallel] at once, and returns
// the answers in the order of names whichever finished first. A fault in one
// of the lookups is raised here, in the caller's own goroutine and once the
// rest have ended, as it would have been when they ran one after another.
//
// A LAUNCH THAT FAILED IS ASKED AGAIN, ALONE. Eight children at once can
// spend what a busy computer has left (file descriptors, processes, memory)
// and a probe that could not be started would otherwise read as a tool with no
// version, which is how a PostgreSQL major-version mismatch could be missed.
// When every lookup has ended, each one that never launched is asked once more,
// one after another, which is the load the loop always put on the machine, and
// each retry has the probe's own fresh deadline. A tool that did answer, by
// failing or by hanging until its deadline, is never asked again. A retry that
// cannot launch either leaves the name present with no version, as it was.
func lookUp(names []string, ask func(name string) sighting) []sighting {
	found := make([]sighting, len(names))
	faults := make([]any, len(names))
	var wg sync.WaitGroup
	gate := make(chan struct{}, probeParallel)
	for i, name := range names {
		gate <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			defer func() { faults[i] = recover() }()
			found[i] = ask(name)
		}()
	}
	wg.Wait()
	for _, fault := range faults {
		if fault != nil {
			panic(fault)
		}
	}
	for i, name := range names {
		if found[i].unlaunched {
			found[i] = ask(name)
		}
	}
	return found
}

// distinct keeps the first of each name. A tool the probe table knows is also
// named by the inventory whenever the chat used it, and asking its version
// twice would only spend the same child process again for the same answer.
func distinct(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := names[:0:0]
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func lookupNames(inv inventory.Inventory) []string {
	var names []string
	for name := range inventory.DefaultProbes {
		names = append(names, name)
	}
	for _, t := range inv.Tools {
		names = append(names, t.Name)
	}
	return append(names, serviceNames(inv)...)
}

func serviceNames(inv inventory.Inventory) []string {
	var names []string
	for _, s := range inv.Services {
		names = append(names, s.Name)
	}
	return names
}

func localGPU() bool {
	if runtime.GOOS == "darwin" {
		return true // Metal
	}
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		return true
	}
	_, err := os.Stat("/dev/nvidia0")
	return err == nil
}
