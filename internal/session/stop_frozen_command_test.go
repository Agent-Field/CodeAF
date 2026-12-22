//go:build !windows

package session

// A PERSON'S STOP ENDS A TURN WHOSE COMMAND WILL NOT END BY ITSELF.
//
// The walkthrough of 2026-12-20: an Afi conversation's `find` over the home
// folder sat behind macOS's privacy prompts while the person declined them one
// by one, then pressed Stop. A command held like that answers no polite signal
// and never reaches its own end. Here the shell ignores TERM, INT and HUP, and
// its child has stopped itself, as a process frozen on something outside it
// is. The app's Stop ([Agent.InterruptWithin] with [StopGrace]) must end the
// turn in its first stage, well before the bound that abandons a turn, say the
// command was aborted, and leave nothing of the command's process group
// running.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/processgroup"
)

func TestAPersonsStopEndsATurnWhoseCommandIsFrozenAndEndsItsGroup(t *testing.T) {
	childFile := filepath.Join(t.TempDir(), "child.pid")
	args, _ := json.Marshal(map[string]any{
		"command": `trap '' TERM INT HUP; sh -c 'echo $$ > ` + childFile + `; kill -STOP $$' & wait; sleep 600`,
		"timeout": 600,
	})
	completer := &scriptedCompleter{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) {
			return toolResponse("frozen", "bash", string(args)), nil
		},
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("stopped"), nil },
	}}
	agent, _ := newTestAgent(t, completer, nil)
	events := mustSubmit(t, agent, "look through the files")

	var child int
	waitFor(t, "the frozen command to start", func() bool {
		raw, err := os.ReadFile(childFile)
		if err != nil || len(agent.inFlightBash.snapshot()) != 1 {
			return false
		}
		child, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		return child > 0
	})
	shell := agent.inFlightBash.snapshot()[0].Process().Process.Pid
	t.Cleanup(func() {
		// Never left running past the test that started it.
		_ = processgroup.Kill(shell)
		_ = syscall.Kill(child, syscall.SIGKILL)
	})
	if !processgroup.Alive(shell) {
		t.Fatal("the command was not running before the stop, so the test proves nothing")
	}

	stopped := time.Now()
	agent.InterruptWithin(StopGrace)
	closed := make(chan struct{})
	go func() {
		for range events {
		}
		close(closed)
	}()
	// The first stage, not the bound behind it: a turn abandoned at StopGrace
	// would also close, and would be the stop the person had to wait out.
	select {
	case <-closed:
	case <-time.After(StopGrace / 2):
		t.Fatalf("the turn was still open %s after the person's stop", StopGrace/2)
	}
	if took := time.Since(stopped); took > 3*time.Second {
		t.Errorf("the stop took %s to end the turn", took)
	}

	gone := func(alive func() bool) bool {
		deadline := time.Now().Add(5 * time.Second)
		for alive() {
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(5 * time.Millisecond)
		}
		return true
	}
	if !gone(func() bool { return processgroup.Alive(shell) }) {
		t.Fatalf("the turn ended and the command's group (pid %d) was still running", shell)
	}
	if !gone(func() bool { return processgroup.ProcessAlive(child) }) {
		t.Fatalf("the turn ended and the frozen child (pid %d) was still there", child)
	}

	var aborted bool
	for _, message := range agent.snapshot() {
		if message.Role == "tool" && strings.Contains(messageText(message), "Command aborted") {
			aborted = true
		}
	}
	if !aborted {
		t.Fatal("the command's result does not say it was aborted")
	}
}
