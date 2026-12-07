//go:build linux || darwin

package session

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/approval"
	procexec "github.com/Agent-Field/codeaf/internal/executor"
)

// A Factory Task delegate proposed killing pid 54713, another session's
// thirty-hour-old `npm exec playwright install chromium`, as "the hung job"
// (t-fl9l). An agent's kill of a process its own commands did not start is
// refused at the gate, under any policy; one of its own still runs.
func TestAnAgentMayNotSignalAProcessItDidNotStart(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.ApprovalPolicy = &approval.Policy{Default: approval.ActionAllow}
	})
	start := func(env []string) int {
		cmd := exec.Command("/bin/sleep", "300")
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd.Process.Pid
	}
	foreign := start([]string{"PATH=/usr/bin:/bin"})
	mine := start(append([]string{"PATH=/usr/bin:/bin"}, procexec.SeatEnvironment(agent.config.seat())...))
	call := func(command string) ai.ToolCall {
		return ai.ToolCall{ID: "c1", Function: ai.ToolCallFunction{Name: "bash", Arguments: `{"command":` + quoteJSON(command) + `}`}}
	}
	result, ok := agent.approve(context.Background(), nil, call("kill -9 "+strconv.Itoa(foreign)))
	if ok || !strings.Contains(result.text, "did not start") || !strings.Contains(result.text, strconv.Itoa(foreign)) {
		t.Fatalf("kill of another session's process = %v %q, want it refused naming the pid", ok, result.text)
	}
	if result, ok := agent.approve(context.Background(), nil, call("kill -TERM "+strconv.Itoa(mine))); !ok {
		t.Fatalf("kill of the agent's own process refused: %q", result.text)
	}
}
