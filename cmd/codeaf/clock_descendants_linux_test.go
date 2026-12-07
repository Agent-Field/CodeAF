//go:build linux

package main

import (
	"bufio"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/home"
)

const clockWindowRoleEnv = "CODEAF_TEST_CLOCK_WINDOW_ROLE"

// A KILLED SUITE LEAVES NO CLOCK BEHIND. A sharded runner builds this package's
// test binary under a name of its own ("suite", not "codeaf.test"), so the
// automations window a test opens took the binary for codeaf and started
// `suite clock` detached from it. The test binary does not run a clock: it
// ignored the word and ran the whole suite with no deadline, whose tests opened
// windows of their own, each in its own state root, so no clock lock stood in
// the way. 680 of them piled up once a run was killed.
//
// Here a copy of this binary named "suite" opens a window the way a test does,
// lives for a while, and is killed outright. No process of that binary may be
// alive afterwards.
func TestAKilledSuiteLeavesNoClockBehind(t *testing.T) {
	if os.Getenv(clockWindowRoleEnv) == "window" {
		release := keepAutomationsWindow("suite")
		defer release()
		os.Stdout.WriteString("window open\n")
		time.Sleep(10 * time.Minute)
		return
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	suite := filepath.Join(dir, "suite")
	copyExecutable(t, suite)
	// Registered after the folder, so it runs before the folder is removed and
	// /proc still names the binary by its path.
	t.Cleanup(func() { killEveryProcessOf(suite) })

	parent := osexec.Command(suite, "-test.run=^TestAKilledSuiteLeavesNoClockBehind$", "-test.v")
	parent.Env = append(withoutEnv(os.Environ(), "CODEAF_NO_AUTOMATIONS", home.EnvVar),
		clockWindowRoleEnv+"=window", home.EnvVar+"="+filepath.Join(dir, "home"))
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Process.Kill(); _ = parent.Wait() }()
	lines := bufio.NewScanner(out)
	for lines.Scan() && lines.Text() != "window open" {
	}
	go func() { _, _ = io.Copy(io.Discard, out) }()
	// The window starts its clock at once; give it time to.
	time.Sleep(2 * time.Second)
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = parent.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for {
		left := processesOf(suite)
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("processes of the killed suite still alive: %s", strings.Join(left, "; "))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func copyExecutable(t *testing.T, to string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, body, 0o755); err != nil {
		t.Fatal(err)
	}
}

func withoutEnv(environ []string, names ...string) []string {
	kept := environ[:0:0]
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, n := range names {
			drop = drop || name == n
		}
		if !drop {
			kept = append(kept, kv)
		}
	}
	return kept
}

// processesOf names every live process running binary, as "pid: command line".
func processesOf(binary string) []string {
	entries, _ := os.ReadDir("/proc")
	var found []string
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		exe, err := os.Readlink("/proc/" + e.Name() + "/exe")
		if err != nil || strings.TrimSuffix(exe, " (deleted)") != binary || !processAlive(pid) {
			continue
		}
		cmdline, _ := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		found = append(found, e.Name()+": "+strings.ReplaceAll(strings.TrimRight(string(cmdline), "\x00"), "\x00", " "))
	}
	return found
}

// killEveryProcessOf kills what processesOf finds until nothing is left, so a
// failing run of this test does not leave its own leak behind.
func killEveryProcessOf(binary string) {
	for range 50 {
		left := processesOf(binary)
		if len(left) == 0 {
			return
		}
		for _, p := range left {
			pid, _ := strconv.Atoi(strings.SplitN(p, ":", 2)[0])
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
