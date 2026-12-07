//go:build !windows

package run

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A STEP LEAVES NOTHING LISTENING. Jobs 1-3 of the 2026-12-01 dogfood left
// seven vite dev servers on 5173-5620 after their Test and Proof steps, the
// oldest 50 minutes on. A server started in the background, under nohup, or
// in a session of its own (setsid) escapes the step's process group; the step
// still ends every process it started, and no port it opened stays open.
func TestCheckStepLeavesNoListenerBehind(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	plain, escaped := filepath.Join(dir, "plain"), filepath.Join(dir, "escaped")
	helper := fmt.Sprintf("%q -test.run='^TestCheckReapHelperProcess$' -test.timeout=0", bin)
	command := strings.Join([]string{
		fmt.Sprintf("CODEAF_REAP_HELPER=serve CODEAF_REAP_FILE=%q nohup %s >/dev/null 2>&1 &", plain, helper),
		fmt.Sprintf("CODEAF_REAP_HELPER=escape CODEAF_REAP_FILE=%q %s >/dev/null 2>&1", escaped, helper),
		fmt.Sprintf("while [ ! -s %q ] || [ ! -s %q ]; do sleep 0.05; done", plain, escaped),
	}, "\n")
	job := Job{
		Item:  factory.Item{Repo: "codeaf"},
		Stage: factory.Stage{Name: "proof", Kind: factory.StageKind("check"), Ask: command, Until: factory.UntilGreen},
		Dir:   dir,
	}
	res, err := NewCheckExecutor(CheckOptions{Timeout: time.Minute}).Run(context.Background(), job)
	servers := []string{plain, escaped}
	t.Cleanup(func() {
		for _, file := range servers {
			if _, pid, ok := readServer(file); ok {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	if err != nil || !res.Done {
		t.Fatalf("step %+v %v", res, err)
	}
	for _, file := range servers {
		port, pid, ok := readServer(file)
		if !ok {
			t.Fatalf("%s: no server started", filepath.Base(file))
		}
		if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 500*time.Millisecond); err == nil {
			_ = conn.Close()
			t.Errorf("%s server (pid %d) still listens on %d after its step ended", filepath.Base(file), pid, port)
		}
		if !gone(pid, 3*time.Second) {
			t.Errorf("%s server (pid %d) still runs after its step ended", filepath.Base(file), pid)
		}
	}
}

func TestCheckStepReapsUnmarkedDetachedGrandchild(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	server := filepath.Join(dir, "grandchild")
	t.Cleanup(func() {
		if _, pid, ok := readServer(server); ok {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	command := fmt.Sprintf("CODEAF_REAP_HELPER=wrapper CODEAF_REAP_FILE=%q %q -test.run='^TestCheckReapHelperProcess$' -test.timeout=0 >/dev/null 2>&1 &\nwhile [ ! -s %q ]; do sleep 0.05; done", server, bin, server)
	res, err := NewCheckExecutor(CheckOptions{Timeout: 10 * time.Second}).Run(context.Background(), Job{
		Dir: dir, Item: factory.Item{Repo: "codeaf"},
		Stage: factory.Stage{Name: "proof", Kind: factory.StageKind("check"), Ask: command, Until: factory.UntilGreen},
	})
	if err != nil || !res.Done {
		t.Fatalf("step %+v %v", res, err)
	}
	if _, pid, ok := readServer(server); !ok || !gone(pid, time.Second) {
		t.Fatalf("detached grandchild %d was not reaped", pid)
	}
}

// TestCheckReapHelperProcess is the server the step above starts; run any
// other way it does nothing. "escape" starts it again in a new session and
// returns at once, as `setsid npm run dev &` does.
func TestCheckReapHelperProcess(t *testing.T) {
	mode, file := os.Getenv("CODEAF_REAP_HELPER"), os.Getenv("CODEAF_REAP_FILE")
	switch mode {
	case "wrapper":
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Env = []string{"CODEAF_REAP_HELPER=escape_unmarked", "CODEAF_REAP_FILE=" + file}
		if err := cmd.Run(); err != nil {
			os.Exit(2)
		}
	case "escape", "escape_unmarked":
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Env = append(os.Environ(), "CODEAF_REAP_HELPER=serve")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			os.Exit(2)
		}
		if mode == "escape_unmarked" {
			_ = cmd.Wait()
		}
		os.Exit(0)
	case "serve":
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(2)
		}
		line := fmt.Sprintf("%d %d", ln.Addr().(*net.TCPAddr).Port, os.Getpid())
		if os.WriteFile(file+".tmp", []byte(line), 0o600) != nil || os.Rename(file+".tmp", file) != nil {
			os.Exit(2)
		}
		for {
			conn, err := ln.Accept()
			if err == nil {
				_ = conn.Close()
			}
		}
	}
}

func readServer(file string) (port, pid int, ok bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0, 0, false
	}
	_, err = fmt.Sscanf(string(raw), "%d %d", &port, &pid)
	return port, pid, err == nil && port > 0 && pid > 0
}

// gone waits for pid to stop running; a zombie left for its new parent to reap
// is gone.
func gone(pid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for {
		if syscall.Kill(pid, 0) != nil || zombie(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func zombie(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}
