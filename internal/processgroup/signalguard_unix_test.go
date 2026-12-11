//go:build linux || darwin

package processgroup

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// AN AGENT STOPS ONLY WHAT IT STARTED. A Factory Task delegate, told to stop
// its own hung browser command, proposed killing pid 54713 — `npm exec
// playwright install chromium`, thirty hours old, from another repository's
// session — as "the hung job" (t-fl9l). The mixed command is refused before
// it runs, naming the foreign PID even when an owned PID comes first.
func TestAnAgentMaySignalOnlyProcessesItStarted(t *testing.T) {
	own := AgentRunEnv + "=" + NewMarker()
	foreign := startSleep(t, nil, "301.25")
	mine := startSleep(t, []string{own}, "302.25")
	// A child that cleared its environment still belongs to the marked shell's
	// group, including on systems where the shell's environment is hidden.
	parent := exec.Command("/bin/sh", "-c", "env -i /bin/sleep 303.25 & wait")
	parent.Env = []string{own, "PATH=/usr/bin:/bin"}
	ConfigureDetached(parent)
	if err := Start(parent); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Kill(parent.Process.Pid); _ = parent.Wait() })
	child := waitForChild(t, parent.Process.Pid)

	owned := []string{own}
	f, m, c := strconv.Itoa(foreign), strconv.Itoa(mine), strconv.Itoa(child)
	refused := []string{
		"kill " + f,
		"kill -9 " + f,
		"kill -s TERM " + m + " " + f,
		"sudo kill -KILL " + f,
		"cd /tmp && kill -INT " + f,
		"bash -c 'kill -9 " + f + "'",
		"kill -9 -1",
		"pkill -f 'sleep 301.25'",
		"pkill -9 -f sleep",
		"killall sleep",
		"nice -n 10 kill " + f,
		"sudo -u root kill " + f,
		"timeout -s KILL 5 kill " + f,
		"time kill " + f,
		"echo " + f + " | xargs kill -9 " + f,
	}
	for _, command := range refused {
		why := SignalRefusal(command, owned)
		if why == "" {
			t.Errorf("%q ran: it signals a process this agent did not start", command)
			continue
		}
		if strings.Contains(command, f) && !strings.Contains(why, f) {
			t.Errorf("%q refused without naming pid %s: %q", command, f, why)
		}
	}
	for _, command := range []string{
		"kill " + m,
		"kill -9 " + m + " " + c,
		"kill -TERM " + c,
		"pkill -f 'sleep 302.25'",
		"kill %1",
		"kill $SERVER_PID",
		"kill -l",
		"echo kill " + f,
		"git status",
	} {
		if why := SignalRefusal(command, owned); why != "" {
			t.Errorf("%q refused: %s", command, why)
		}
	}
	// With no marker of its own an agent owns nothing it could name.
	if SignalRefusal("kill "+m, nil) == "" {
		t.Error("an agent with no marker signalled a process by pid")
	}
}

func startSleep(t *testing.T, env []string, seconds string) int {
	t.Helper()
	cmd := exec.Command("/bin/sleep", seconds)
	cmd.Env = append([]string{"PATH=/usr/bin:/bin"}, env...)
	if len(env) != 0 {
		Configure(cmd)
	}
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

func TestSignalGuardRecognizesEarlierBackgroundJob(t *testing.T) {
	for _, group := range []struct {
		name      string
		configure func(*exec.Cmd)
	}{
		{name: "own group", configure: Configure},
		{name: "own session", configure: ConfigureDetached},
	} {
		t.Run(group.name, func(t *testing.T) {
			own := AgentRunEnv + "=" + NewMarker()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `env -i /bin/sleep 300 </dev/null >/dev/null 2>&1 & printf '%s\n' "$!"`)
			cmd.Env = []string{own, "PATH=/usr/bin:/bin"}
			cmd.WaitDelay = time.Second
			group.configure(cmd)
			var output bytes.Buffer
			cmd.Stdout = &output
			if err := Start(cmd); err != nil {
				t.Fatal(err)
			}
			pgid := cmd.Process.Pid
			t.Cleanup(func() { _ = Kill(pgid) })
			if err := cmd.Wait(); err != nil {
				t.Fatalf("wait for launcher: %v", err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(output.String()))
			if err != nil || pid <= 1 {
				t.Fatalf("launcher returned invalid child PID %q", output.String())
			}
			what := waitForSleep(t, pid, "300")
			table := readProcessTable()
			if syscall.Kill(pgid, 0) != syscall.ESRCH || table.group[pid] != pgid || table.parent[pid] == pgid || processHasMarker(pid, own) {
				t.Fatalf("expected an unmarked child %d in group %d after its leader exited", pid, pgid)
			}
			if why := SignalRefusal("kill "+strconv.Itoa(pid), []string{own}); why != "" {
				t.Fatalf("refused to signal the agent's earlier background job: %s", why)
			}
			t.Run("different agent", func(t *testing.T) {
				assertSignalGuardRefusesPID(t, pid, what, []string{AgentRunEnv + "=" + NewMarker()})
			})
			t.Run("foreign process", func(t *testing.T) {
				const seconds = "304.25"
				foreign := exec.Command("/bin/sleep", seconds)
				foreign.Env = []string{"PATH=/usr/bin:/bin"}
				Configure(foreign)
				if err := foreign.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = foreign.Process.Kill(); _ = foreign.Wait() })
				pid := foreign.Process.Pid
				assertSignalGuardRefusesPID(t, pid, waitForSleep(t, pid, seconds), []string{own})
			})
		})
	}
}

func TestSignalGuardRefusesReusedProcessGroup(t *testing.T) {
	const seconds = "305.25"
	cmd := exec.Command("/bin/sleep", seconds)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	Configure(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	what := waitForSleep(t, pid, seconds)
	start, ok := readProcessStart(pid)
	if !ok {
		t.Fatalf("cannot read start time of group leader %d", pid)
	}
	owned := []string{AgentRunEnv + "=" + NewMarker()}
	t.Cleanup(func() {
		signalGroups.Lock()
		delete(signalGroups.byID, pid)
		signalGroups.Unlock()
	})
	rememberSignalGroup(pid, owned)
	if why := SignalRefusal("kill "+strconv.Itoa(pid), owned); why != "" {
		t.Fatalf("refused to signal the live leader with its recorded identity: %s", why)
	}
	signalGroups.Lock()
	signalGroups.byID[pid] = signalGroup{start: start + 1, markers: owned}
	signalGroups.Unlock()
	assertSignalGuardRefusesPID(t, pid, what, owned)
}

func TestSignalGuardAllowsSameCommandKill(t *testing.T) {
	const script = `/bin/sleep 300 & pid=$!; kill "$pid" || exit 1; wait "$pid"; test "$?" -gt 128`
	own := AgentRunEnv + "=" + NewMarker()
	if why := SignalRefusal(script, []string{own}); why != "" {
		t.Fatalf("refused to signal a job in the command that started it: %s", why)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
	cmd.Env = []string{own, "PATH=/usr/bin:/bin"}
	ConfigureDetached(cmd)
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Kill(cmd.Process.Pid) })
	if err := cmd.Wait(); err != nil {
		t.Fatalf("start and kill in one command: %v", err)
	}
}

// Linux can report the new process name before its command line is readable.
// Wait for both so the refusal assertion has a stable process description.
func waitForSleep(t *testing.T, pid int, seconds string) string {
	t.Helper()
	want := "/bin/sleep " + seconds
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if name, line := processCommand(pid); name == "sleep" && line == want {
			return line
		}
		if time.Now().After(deadline) {
			t.Fatalf("process %d did not expose command line %q", pid, want)
		}
	}
}

func assertSignalGuardRefusesPID(t *testing.T, pid int, what string, owned []string) {
	t.Helper()
	command := "kill " + strconv.Itoa(pid)
	want := fmt.Sprintf("Refused: `%s` would signal pid %d (%s), which this agent did not start. An agent may stop only processes it started; if this one must stop, tell the person what it is and let them stop it.", command, pid, what)
	if got := SignalRefusal(command, owned); got != want {
		t.Errorf("signal refusal = %q, want %q", got, want)
	}
}

func waitForChild(t *testing.T, pgid int) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, pid := range Members(pgid) {
			if name, _ := processCommand(pid); pid != pgid && name == "sleep" {
				return pid
			}
		}
	}
	t.Fatalf("no sleep started in process group %d", pgid)
	return 0
}
