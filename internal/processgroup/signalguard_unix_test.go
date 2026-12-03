//go:build linux || darwin

package processgroup

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// AN AGENT STOPS ONLY WHAT IT STARTED. A Factory Task delegate, told to stop
// its own hung browser command, proposed killing pid 54713 — `npm exec
// playwright install chromium`, thirty hours old, from another repository's
// session — as "the hung job" (t-fl9l). A signal to a process that neither
// carries the agent's own marker nor descends from one that does is refused
// before the command runs, with the pid and what it is.
func TestAnAgentMaySignalOnlyProcessesItStarted(t *testing.T) {
	own := AgentRunEnv + "=" + NewMarker()
	foreign := startSleep(t, nil, "301.25")
	mine := startSleep(t, []string{own}, "302.25")
	// A child that cleared its environment is still the agent's while its
	// marked parent holds it.
	parent := exec.Command("/bin/sh", "-c", "env -i /bin/sleep 303.25 & wait")
	parent.Env = []string{own, "PATH=/usr/bin:/bin"}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parent.Process.Kill(); _ = parent.Wait() })
	child := waitForChild(t, "303.25")
	t.Cleanup(func() { _ = exec.Command("kill", "-9", strconv.Itoa(child)).Run() })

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
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

func waitForChild(t *testing.T, arg string) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		out, _ := exec.Command("pgrep", "-f", "sleep "+arg).Output()
		if fields := strings.Fields(string(out)); len(fields) > 0 {
			pid, err := strconv.Atoi(fields[0])
			if err == nil {
				return pid
			}
		}
	}
	t.Fatalf("no sleep %s started", arg)
	return 0
}
