package furrowbin

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The validation contract for the engine capability probe, in the words of the
// person and the desktop that wait on it:
//
//   - A codeaf starting on a home that has already proven this engine capable
//     asks the engine nothing: no process is started for the question.
//   - A start that has to ask still answers exactly what it always answered, and
//     asks the eleven questions at once, not one after another.
//   - A no is never remembered: it may be a busy machine, and a remembered no
//     would take moving chats away until somebody found the file.
//   - Changing the engine (a new build, a developer's own binary) re-asks.
//   - The name the embedded engine lives under does not change, and reaching it
//     does not copy the archive into memory.

// fakeEngine writes a Unix shell script that answers like a capable engine and
// appends one line to a log for every start, so a test can count the questions.
// help is what `--help` prints; failing, when non-empty, is the argument that
// makes it exit with an error.
func fakeEngine(t *testing.T, failing string) (program, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("this fake engine is a Unix shell script; K1 exercises the native engine")
	}
	dir := t.TempDir()
	program, log = filepath.Join(dir, "furrow"), filepath.Join(dir, "starts.log")
	help := "--timeline ID --changed PATH --changed-stdin --cell-dir DIR --plan TOKEN"
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	if failing != "" {
		script += "if [ \"$1\" = \"" + failing + "\" ]; then exit 2; fi\n"
	}
	script += "printf '%s\\n' '" + help + "'\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return program, log
}

func starts(t *testing.T, log string) int {
	t.Helper()
	body, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(body), "\n")
}

// withHome gives the test a state root of its own, so the remembered answer is
// the test's and never the machine's.
func withHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CODEAF_HOME", root)
	return root
}

func TestAHomeThatAlreadyProvedTheEngineAsksItNothing(t *testing.T) {
	withHome(t)
	program, log := fakeEngine(t, "")
	if !probeCellsRemembered(program) {
		t.Fatal("a capable engine was refused")
	}
	asked := starts(t, log)
	if want := len(cellsVerbs) + 2; asked != want {
		t.Fatalf("the first start asked %d questions, want %d (root help, every verb, hook turn-end)", asked, want)
	}
	// A second process on the same home: nothing in memory, the file is all it has.
	if !probeCellsRemembered(program) {
		t.Fatal("a capable engine was refused the second time")
	}
	if now := starts(t, log); now != asked {
		t.Fatalf("a home that had proved the engine started it %d more times", now-asked)
	}
}

func TestANoIsNeverRemembered(t *testing.T) {
	root := withHome(t)
	program, log := fakeEngine(t, "serve")
	if probeCellsRemembered(program) {
		t.Fatal("an engine without a verb was accepted")
	}
	first := starts(t, log)
	if probeCellsRemembered(program) {
		t.Fatal("an engine without a verb was accepted the second time")
	}
	if starts(t, log) == first {
		t.Fatal("a refusal was remembered: the second start asked nothing")
	}
	if entries, _ := filepath.Glob(filepath.Join(root, "bin", "cells-*")); len(entries) != 0 {
		t.Fatalf("a refusal left files behind: %v", entries)
	}
}

func TestAChangedEngineIsAskedAgain(t *testing.T) {
	withHome(t)
	program, log := fakeEngine(t, "")
	if !probeCellsRemembered(program) {
		t.Fatal("a capable engine was refused")
	}
	asked := starts(t, log)
	// The same path, now a different program: a build that lost a verb. Its size
	// differs, which is what a remembered yes is checked against.
	crippled := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nexit 2\n# this engine is older and a different size\n"
	if err := os.WriteFile(program, []byte(crippled), 0o700); err != nil {
		t.Fatal(err)
	}
	if probeCellsRemembered(program) {
		t.Fatal("a replaced engine kept the yes its predecessor had earned")
	}
	if starts(t, log) == asked {
		t.Fatal("a replaced engine was not asked")
	}
}

func TestAChangedModificationTimeAloneIsAskedAgain(t *testing.T) {
	withHome(t)
	program, log := fakeEngine(t, "")
	if !probeCellsRemembered(program) {
		t.Fatal("a capable engine was refused")
	}
	asked := starts(t, log)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(program, later, later); err != nil {
		t.Fatal(err)
	}
	if !probeCellsRemembered(program) {
		t.Fatal("a capable engine was refused after a touch")
	}
	if starts(t, log) == asked {
		t.Fatal("a touched engine was trusted without being asked")
	}
}

func TestTheQuestionsAreAskedAtOnce(t *testing.T) {
	withHome(t)
	if runtime.GOOS == "windows" {
		t.Skip("this fake engine is a Unix shell script")
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "furrow")
	want := len(cellsVerbs) + 2
	// Every start announces itself and then waits until all of them have: asked
	// one after another, the first would wait for questions that are not yet
	// being asked, and the probe would time out and refuse. Nothing here reads a
	// clock to decide; the wait is only a bound so a broken probe fails.
	script := "#!/bin/sh\ncd '" + dir + "'\n: > \"started.$$\"\nn=0\nwhile [ $(ls started.* | wc -l) -lt " + strconv.Itoa(want) + " ]; do\n  n=$((n+1)); [ $n -gt 400 ] && exit 3\n  sleep 0.01\ndone\nprintf '%s\\n' '--timeline ID --changed PATH --changed-stdin --cell-dir DIR --plan TOKEN'\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if !probeCells(program) {
		t.Fatalf("the questions were not asked at once: an engine that answers only when all %d are in flight was refused", want)
	}
}

func TestAMissingVerbStillRefusesEvenWhenAskedAtOnce(t *testing.T) {
	withHome(t)
	for _, verb := range append([]string{"--help", "hook"}, cellsVerbs...) {
		program, _ := fakeEngine(t, verb)
		if probeCellsRemembered(program) {
			t.Fatalf("an engine that fails %q was accepted", verb)
		}
	}
}

func TestACellsMemoryThatCannotBeWrittenIsJustNoMemory(t *testing.T) {
	root := withHome(t)
	// bin is a file, so nothing can be written under it.
	if err := os.WriteFile(filepath.Join(root, "bin"), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	program, log := fakeEngine(t, "")
	if !probeCellsRemembered(program) {
		t.Fatal("an unwritable memory refused a capable engine")
	}
	asked := starts(t, log)
	if !probeCellsRemembered(program) || starts(t, log) == asked {
		t.Fatal("with no memory the engine must be asked every time")
	}
}

func TestTheProbeAndItsMemoryAskTheSameQuestions(t *testing.T) {
	// The memory is keyed to cellsContract. If the probe asked for something the
	// contract did not name, a yes given to the older question would be believed
	// for the newer one.
	contract := cellsContract()
	for _, word := range append(append([]string{cellsRootFlag}, cellsVerbs...), cellsTurnEndFlags...) {
		if !strings.Contains(contract, word) {
			t.Errorf("the contract %q does not name %q, which the probe asks", contract, word)
		}
	}
}

func TestStreamedStampEqualsTheStampOfTheBytesAndHoldsNothing(t *testing.T) {
	// A stand-in for the six megabytes: incompressible-looking and big enough
	// that a copy would show.
	archive := bytes.Repeat([]byte("0123456789abcdef"), 6<<20/16)
	want := stamp(archive)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got, err := streamStamp(bytes.NewReader(archive))
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("streamed stamp %s differs from the stamp of the bytes %s: the engine would be extracted under a new name", got, want)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("hashing a %d-byte archive allocated %d bytes; it must be streamed, not copied", len(archive), allocated)
	}
}

func TestTheEmbeddedEngineIsFoundUnderTheNameItAlwaysHad(t *testing.T) {
	if !Embedded() {
		t.Skip("this build carries no furrow")
	}
	root := withHome(t)
	forgetEnsured()
	archive, err := staged.ReadFile(stagedName())
	if err != nil {
		t.Fatal(err)
	}
	want := installPath(filepath.Join(root, "bin"), Version(), archive)
	got, err := Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("the engine was put at %s, want %s: a new name would extract it again for every person", got, want)
	}
	// And a start on a home that already has it takes the steady-state road,
	// which allocates nothing like the archive.
	forgetEnsured()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	again, err := Ensure()
	runtime.ReadMemStats(&after)
	if err != nil || again != want {
		t.Fatalf("second Ensure answered (%q, %v), want %s", again, err, want)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > uint64(len(archive))/4 {
		t.Fatalf("finding an installed engine allocated %d bytes for a %d-byte archive", allocated, len(archive))
	}
}
