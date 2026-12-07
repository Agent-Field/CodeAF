//go:build linux || darwin

package session

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/Agent-Field/codeaf/internal/approval"
)

// AN AGENT STOPS ONLY WHAT IT STARTED, AND A SCRIPT IS NO EXCEPTION. A kill of
// a process this agent's commands did not start is refused at the gate under
// any policy (consent.go); the kill a script's nested bash call makes meets the
// same gate as the one the model makes directly.
func TestAScriptMayNotSignalAProcessTheAgentDidNotStart(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.chatScript = true
		config.ApprovalPolicy = &approval.Policy{Default: approval.ActionAllow}
	})
	cmd := exec.Command("/bin/sleep", "300")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	foreign := strconv.Itoa(cmd.Process.Pid)
	kill := "kill -9 " + foreign

	if direct := directBash(t, agent, kill); !direct.isError || !strings.Contains(direct.text, "did not start") {
		t.Fatalf("the direct kill was not refused, so the pair proves nothing: %q", direct.text)
	}
	result := runScriptCall(t, agent, scriptTryBash(t, kill))
	if !strings.Contains(result.text, "refused: ") || !strings.Contains(result.text, "did not start") || !strings.Contains(result.text, foreign) {
		t.Errorf("a script's kill of another session's process was not refused naming the pid: %q", result.text)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("the process the agent did not start is gone: %v", err)
	}
}
