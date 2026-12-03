//go:build unix

package session

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// t-8zrj: a Factory step's command that hangs (a headless browser that never
// answers) is bounded. With a command limit set, the command is killed with
// its whole process group when the limit fires, never kept running as a
// background job the step then waits on, and the call says it timed out.
func TestAStepCommandPastItsLimitIsKilledAndSaysItTimedOut(t *testing.T) {
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.BashBackgroundAfterSeconds = 30
		config.CommandLimitSeconds = 1
	})
	pidFile := filepath.Join(workspace, "child.pid")
	started := time.Now()
	answer, isError := runBash(t, context.Background(), agent, map[string]any{
		"command": "sleep 600 & echo $! > " + pidFile + "; wait",
		"timeout": 600,
	})
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("the call took %v, want about the one-second limit", took)
	}
	if !isError || !strings.Contains(answer, "Command timed out after 1 seconds") {
		t.Fatalf("got %q (error %v), want the timed-out result", answer, isError)
	}
	if list := agent.jobs.list(); list != "No background jobs." {
		t.Fatalf("the timed-out command was kept as a job: %q", list)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the command's child to be gone", func() bool {
		return syscall.Kill(pid, 0) == syscall.ESRCH || zombie(pid)
	})
}

// zombie says pid has exited and waits only to be reaped by whoever adopted it.
func zombie(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	return len(fields) > 0 && fields[0] == "Z"
}
