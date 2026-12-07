//go:build linux || darwin

package headless

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for a browser that eats memory.
func TestMain(m *testing.M) {
	if mb := os.Getenv("HEADLESS_TEST_EAT_MB"); mb != "" {
		eat(mb)
		return
	}
	os.Exit(m.Run())
}

func eat(mb string) {
	n := 0
	for _, r := range mb {
		n = n*10 + int(r-'0')
	}
	held := make([][]byte, 0, n)
	for i := 0; i < n; i++ {
		chunk := make([]byte, 1<<20)
		for j := range chunk {
			chunk[j] = 1
		}
		held = append(held, chunk)
	}
	time.Sleep(time.Minute)
	_ = held
}

// A browser that never answers is stopped at its wall time, its whole process
// group with it, and the ending says so.
func TestABrowserPastItsWallTimeIsStoppedWithItsChildren(t *testing.T) {
	pidFile := t.TempDir() + "/child.pid"
	cmd := exec.Command("/bin/sh", "-c", "sleep 600 & echo $! > "+pidFile+"; wait")
	started := time.Now()
	end := Run(context.Background(), cmd, Limits{Wall: time.Second, MemoryBytes: 1 << 30})
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("stopped after %v, want about one second", took)
	}
	if !end.TimedOut || end.OverMemory {
		t.Fatalf("ending = %+v, want timed out", end)
	}
	if !strings.Contains(end.Error(), "1s") {
		t.Fatalf("the ending does not say its limit: %q", end.Error())
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := 0
	for _, r := range strings.TrimSpace(string(raw)) {
		pid = pid*10 + int(r-'0')
	}
	gone(t, pid)
}

// A browser that grows past its memory limit is stopped, and the ending says
// it was the memory.
func TestABrowserPastItsMemoryLimitIsStopped(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "HEADLESS_TEST_EAT_MB=300")
	end := Run(context.Background(), cmd, Limits{Wall: 30 * time.Second, MemoryBytes: 100 << 20})
	if !end.OverMemory || end.TimedOut {
		t.Fatalf("ending = %+v, want over memory", end)
	}
	if !strings.Contains(end.Error(), "memory") {
		t.Fatalf("the ending does not say memory: %q", end.Error())
	}
}

// A browser that finishes inside its limits ends as it ended.
func TestABrowserInsideItsLimitsEndsNormally(t *testing.T) {
	end := Run(context.Background(), exec.Command("/bin/sh", "-c", "exit 3"), Limits{Wall: 10 * time.Second, MemoryBytes: 1 << 30})
	if end.TimedOut || end.OverMemory || end.Err == nil {
		t.Fatalf("ending = %+v, want the exit status", end)
	}
}

func gone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return
		}
		if stat, err := os.ReadFile("/proc/" + itoa(pid) + "/stat"); err == nil && strings.Contains(string(stat), ") Z ") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("process %d outlived its browser", pid)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
