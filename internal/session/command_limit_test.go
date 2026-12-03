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

// A Factory proof step's headless browser hung for nineteen minutes. The step's
// command limit has to end everything the command started, including a child
// that left the shell's process group (setsid, as a browser launcher or a
// daemonizing script does), and the call's first line says it timed out, so a
// person reading the step's transcript sees why the step moved on.
func TestAStepCommandPastItsLimitEndsEveryChildAndLeadsWithTimedOut(t *testing.T) {
	const limit = 1
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.BashBackgroundAfterSeconds = 30
		config.CommandLimitSeconds = limit
		config.Stage = &fakeStageDoor{}
	})
	inGroup := filepath.Join(workspace, "child.pid")
	escaped := filepath.Join(workspace, "escaped.pid")
	started := time.Now()
	answer, isError := runBash(t, context.Background(), agent, map[string]any{
		"command": "sleep 600 & echo $! > " + inGroup +
			"; setsid sh -c 'echo $$ > " + escaped + "; exec sleep 600' & wait",
		"timeout": 600,
	})
	// The limit, the one-second grace between TERM and KILL, and slack for a
	// loaded machine; the escaped child's open pipe must not add WaitDelay.
	if took := time.Since(started); took > (limit+1+2)*time.Second {
		t.Fatalf("the call took %v, want the %ds limit plus the grace", took, limit)
	}
	if first, _, _ := strings.Cut(answer, "\n"); !isError || first != "Timed out after 1 s" {
		t.Fatalf("got %q (error %v), want the first line %q", answer, isError, "Timed out after 1 s")
	}
	for _, file := range []string{inGroup, escaped} {
		pid := readPID(t, file)
		waitForGone(t, file, pid)
	}
}

func readPID(t *testing.T, file string) int {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// waitForGone allows a moment for the kernel to finish the kill, much shorter
// than [waitFor]'s, because the call has already returned by now.
func waitForGone(t *testing.T, what string, pid int) {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for syscall.Kill(pid, 0) != syscall.ESRCH && !zombie(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the process from %s (pid %d) outlived the timed-out call", filepath.Base(what), pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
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

// THE PERSON SEES IT. A step's transcript is what the desk shows for the step,
// so the line that says the command timed out is the first line of the call's
// recorded result, and the step goes on to its next answer.
func TestAStepCommandPastItsLimitLeadsItsTranscriptResultWithTimedOut(t *testing.T) {
	transcript := filepath.Join(t.TempDir(), "talk.jsonl")
	completer := &scriptedCompleter{steps: []step{
		bashCall("c1", "sleep 600"),
		finalText("the screenshot is not shown"),
	}}
	agent, _ := newTestAgent(t, completer, func(config *Config) {
		config.BashBackgroundAfterSeconds = 30
		config.CommandLimitSeconds = 1
		config.Stage = &fakeStageDoor{}
		config.SessionFile = transcript
	})
	drain(t, mustSubmit(t, agent, "prove it"))
	if first, _, _ := strings.Cut(toolResultText(t, agent, "c1"), "\n"); first != "Timed out after 1 s" {
		t.Fatalf("the call's result begins %q, want %q", first, "Timed out after 1 s")
	}
	raw, err := os.ReadFile(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `Timed out after 1 s\n`) {
		t.Fatalf("the transcript does not carry the timed-out line:\n%s", raw)
	}
}
