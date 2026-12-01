package main

import (
	"bufio"
	"os"
	osexec "os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const ownedChildRoleEnv = "CODEAF_TEST_OWNED_CHILD_ROLE"

// KILL THE PARENT, AND ITS CHILD GOES. A test binary standing in for a test
// starts a child of its own through startOwnedChild, says the child's pid,
// and is killed outright, the way a run past its deadline is: no cleanup of
// its runs. The child must be gone within seconds, by the kernel's death
// signal, and, with that signal off, by its parent's pipe closing.
func TestAChildThisSuiteOwnsDiesWithItsParent(t *testing.T) {
	switch os.Getenv(ownedChildRoleEnv) {
	case "child":
		time.Sleep(10 * time.Minute)
		return
	case "parent", "parent-pipe-only":
		ownedChildDeathSignal = os.Getenv(ownedChildRoleEnv) == "parent"
		child := osexec.Command(os.Args[0], "-test.run=^TestAChildThisSuiteOwnsDiesWithItsParent$")
		child.Env = append(os.Environ(), ownedChildRoleEnv+"=child")
		startOwnedChild(t, child)
		os.Stdout.WriteString("child " + strconv.Itoa(child.Process.Pid) + "\n")
		time.Sleep(10 * time.Minute)
		return
	}
	for _, role := range []string{"parent", "parent-pipe-only"} {
		t.Run(role, func(t *testing.T) {
			parent := osexec.Command(os.Args[0], "-test.run=^TestAChildThisSuiteOwnsDiesWithItsParent$", "-test.v")
			parent.Env = append(os.Environ(), ownedChildRoleEnv+"="+role)
			out, err := parent.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := parent.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = parent.Process.Kill(); _ = parent.Wait() }()
			pid := 0
			lines := bufio.NewScanner(out)
			for pid == 0 && lines.Scan() {
				if rest, ok := strings.CutPrefix(lines.Text(), "child "); ok {
					pid, _ = strconv.Atoi(rest)
				}
			}
			if pid == 0 {
				t.Fatal("the parent never said its child's pid")
			}
			if !processAlive(pid) {
				t.Fatalf("child %d was gone before its parent was killed", pid)
			}
			if err := parent.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = parent.Wait()
			deadline := time.Now().Add(10 * time.Second)
			for processAlive(pid) {
				if time.Now().After(deadline) {
					_ = osexec.Command("kill", "-9", strconv.Itoa(pid)).Run()
					t.Fatalf("child %d outlived its killed parent by 10s", pid)
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}

// processAlive says pid is a live process: present and not a zombie waiting
// for whoever adopted it to reap it.
func processAlive(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	text := string(stat)
	if i := strings.LastIndexByte(text, ')'); i >= 0 && i+2 < len(text) {
		return text[i+2] != 'Z'
	}
	return true
}
