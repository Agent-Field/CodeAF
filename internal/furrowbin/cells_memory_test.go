package furrowbin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeEngine records the questions in order and runs beforeHelp before printing
// a capable answer, so a test can withhold or delay a particular answer.
func fakeEngine(t *testing.T, beforeHelp string, managed bool) (program, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("this fake engine is a Unix shell script; K1 exercises the native engine")
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "starts.log")
	help := "--timeline ID --changed PATH --changed-stdin --cell-dir DIR --plan TOKEN"
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\n" + beforeHelp + "\nprintf '%s\\n' '" + help + "'\n"
	if managed {
		archive, err := Compress([]byte(script))
		if err != nil {
			t.Fatal(err)
		}
		program, err = extractInto(filepath.Join(withHome(t), "bin"), Version(), archive)
		if err != nil {
			t.Fatal(err)
		}
		return program, log
	}
	program = filepath.Join(dir, "furrow")
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return program, log
}

func questions(t *testing.T, log string) []string {
	t.Helper()
	body, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
}

var baseQuestions = []string{
	"--help", "export --help", "published --help", "want --help", "import --help",
	"rebind --help", "materialize --help", "serve --help", "capture-plan --help",
	"sync --help", "hook turn-end --help",
}

func withHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CODEAF_HOME", root)
	return root
}

// A new test process takes the ordinary availability door. The synthetic
// archive was already extracted, so Ensure starts with its installed path.
func TestCellsAvailabilityProcess(t *testing.T) {
	root := os.Getenv("TEST_CELLS_HOME")
	if root == "" {
		return
	}
	t.Setenv("CODEAF_HOME", root)
	ensurePath = os.Getenv("TEST_CELLS_MANAGED")
	fmt.Printf("cells available = %t\n", CellsAvailable())
}

func cellsAnswer(t *testing.T, managed, override string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), cellsProbeTimeout+2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCellsAvailabilityProcess$")
	cmd.Env = append(os.Environ(), "TEST_CELLS_HOME="+os.Getenv("CODEAF_HOME"),
		"TEST_CELLS_MANAGED="+managed, BinaryEnvVar+"="+override)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("availability process: %v\n%s", err, out)
	}
	switch {
	case strings.Contains(string(out), "cells available = true"):
		return true
	case strings.Contains(string(out), "cells available = false"):
		return false
	default:
		t.Fatalf("missing verdict: %s", out)
		return false
	}
}

func TestManagedCellsAnswerSurvivesRestart(t *testing.T) {
	program, log := fakeEngine(t, "", true)
	if !cellsAnswer(t, program, "") || !cellsAnswer(t, program, "") {
		t.Fatal("a capable managed engine was refused")
	}
	if got := questions(t, log); !slices.Equal(got, baseQuestions) {
		t.Fatalf("questions across both starts = %q, want %q", got, baseQuestions)
	}
	// Even an explicit override naming the installed file must ignore its YES.
	if !cellsAnswer(t, program, program) {
		t.Fatal("a capable configured engine was refused")
	}
	if got := questions(t, log)[len(baseQuestions):]; !slices.Equal(got, baseQuestions) {
		t.Fatalf("configured engine asked %q, want %q", got, baseQuestions)
	}
}

func TestConfiguredCellsAnswerIsAlwaysAskedAgain(t *testing.T) {
	root := withHome(t)
	program, log := fakeEngine(t, "[ \"$1\" != serve ] || exit 0", false)
	info, err := os.Stat(program)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if !cellsAnswer(t, "", program) {
			t.Fatalf("configured engine was refused on start %d", i+1)
		}
	}
	if got, want := questions(t, log), slices.Concat(baseQuestions, baseQuestions); !slices.Equal(got, want) {
		t.Fatalf("configured engine questions = %q, want %q", got, want)
	}
	if entries, err := filepath.Glob(filepath.Join(root, "bin", "cells-*")); err != nil || len(entries) != 0 {
		t.Fatalf("configured engine left marker files: %v, %v", entries, err)
	}

	body, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(filepath.Dir(program), "replacement")
	replacement := bytes.Replace(body, []byte("exit 0"), []byte("exit 2"), 1)
	if bytes.Equal(body, replacement) || len(body) != len(replacement) {
		t.Fatal("replacement must change the verdict without changing size")
	}
	if err := os.WriteFile(temporary, replacement, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(temporary, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, program); err != nil {
		t.Fatal(err)
	}
	if now, err := os.Stat(program); err != nil || now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime()) {
		t.Fatalf("replacement did not preserve size and mtime: %v, %v", now, err)
	}
	if cellsAnswer(t, "", program) {
		t.Fatal("same-size replacement inherited the YES")
	}
	if got := questions(t, log)[2*len(baseQuestions):]; !slices.Equal(got, baseQuestions[:8]) {
		t.Fatalf("replacement was asked %q, want the base order through serve", got)
	}
}

func TestManagedCellsProbeUsesTheResolvedPathThroughout(t *testing.T) {
	alias := filepath.Join(t.TempDir(), "alias")
	empty := t.TempDir()
	retarget := "if [ \"$1\" = --help ]; then unlink '" + alias + "' && ln -s '" + empty + "' '" + alias + "'; fi"
	program, log := fakeEngine(t, retarget, true)
	if err := os.Symlink(filepath.Dir(program), alias); err != nil {
		t.Fatal(err)
	}
	if !cellsAnswer(t, filepath.Join(alias, filepath.Base(program)), "") {
		t.Fatal("changing a directory alias interrupted the probe")
	}
	if got := questions(t, log); !slices.Equal(got, baseQuestions) {
		t.Fatalf("questions = %q, want %q", got, baseQuestions)
	}
	if markers, err := filepath.Glob(filepath.Join(filepath.Dir(program), "cells-*.ok")); err != nil || len(markers) != 1 {
		t.Fatalf("want a marker beside the executable that answered, got %v, %v", markers, err)
	}
}

func TestManagedCellsYesRequiresTheSameExecutableAfterProbe(t *testing.T) {
	replace := "if [ \"$1\" = hook ]; then cp -p \"$0\" \"$0.next\" && mv \"$0.next\" \"$0\"; fi"
	program, log := fakeEngine(t, replace, true)
	if !cellsAnswer(t, program, "") {
		t.Fatal("the engine answered all questions before the replacement")
	}
	if got := questions(t, log); !slices.Equal(got, baseQuestions) {
		t.Fatalf("questions = %q, want %q", got, baseQuestions)
	}
	if markers, err := filepath.Glob(filepath.Join(filepath.Dir(program), "cells-*.ok")); err != nil || len(markers) != 0 {
		t.Fatalf("the replaced engine left a marker: %v, %v", markers, err)
	}
}

func TestManagedCellsNoIsNeverRemembered(t *testing.T) {
	program, log := fakeEngine(t, "[ \"$1\" != serve ] || exit 2", true)
	if cellsAnswer(t, program, "") || cellsAnswer(t, program, "") {
		t.Fatal("a managed engine missing a verb was accepted")
	}
	if got, want := questions(t, log), slices.Concat(baseQuestions[:8], baseQuestions[:8]); !slices.Equal(got, want) {
		t.Fatalf("questions = %q, want %q", got, want)
	}
	if entries, err := filepath.Glob(filepath.Join(filepath.Dir(program), "cells-*")); err != nil || len(entries) != 0 {
		t.Fatalf("refusal left marker files: %v, %v", entries, err)
	}
}

func TestCellsProbeKeepsBaseVerdictsAndOrder(t *testing.T) {
	for _, tc := range []struct {
		name, beforeHelp string
		asked            int
		available        bool
	}{
		{name: "all yes", asked: len(baseQuestions), available: true},
		{name: "a question fails", beforeHelp: "[ \"$1\" != serve ] || exit 2", asked: 8},
		// Both questions can finish individually before the deadline. Their
		// combined duration only exceeds it when asked in the base order.
		{name: "the budget is shared", beforeHelp: "case \"$1\" in export|published) exec sleep 3;; esac", asked: 3},
		{name: "executable missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, log := fakeEngine(t, tc.beforeHelp, false)
			if tc.asked == 0 {
				if err := os.Remove(program); err != nil {
					t.Fatal(err)
				}
			}
			if got := probeCells(program); got != tc.available {
				t.Fatalf("available = %t, want %t", got, tc.available)
			}
			if got, want := questions(t, log), baseQuestions[:tc.asked]; !slices.Equal(got, want) {
				t.Fatalf("questions = %q, want %q", got, want)
			}
		})
	}
}

func TestCellsProbeBoundsInheritedStdout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	program, _ := fakeEngine(t, "sleep 30 & echo $! > '"+pidFile+"'; wait", false)
	t.Cleanup(func() {
		if pid, err := os.ReadFile(pidFile); err == nil {
			var child int
			if _, err := fmt.Sscan(string(pid), &child); err == nil {
				if proc, err := os.FindProcess(child); err == nil {
					_ = proc.Kill()
				}
			}
		}
	})
	done := make(chan bool, 1)
	go func() { done <- probeCells(program) }()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("a question that missed the deadline was accepted")
		}
	case <-time.After(cellsProbeTimeout + 1500*time.Millisecond):
		t.Fatal("a descendant held stdout open past the deadline and wait delay")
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
