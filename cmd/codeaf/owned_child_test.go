package main

import (
	"io"
	"os"
	osexec "os/exec"
	"runtime"
	"strconv"
	"testing"
)

// A CHILD THIS SUITE STARTS DIES WITH THE TEST THAT STARTED IT. A test that
// is killed, or a run whose deadline passes, ends without its deferred stops,
// and a child it started lived on, reparented to the system: one machine held
// 385 such orphans. A child started through [startOwnedChild] is in a process
// group of its own, is killed with that group when its test ends, is signalled
// by the kernel when its parent dies (Linux), and, when it is this test binary,
// leaves when its parent's pipe closes ([leaveWithTestParent]).

// testParentPipeEnv names the descriptor a child of this suite reads its
// parent's pipe on.
const testParentPipeEnv = "CODEAF_TEST_PARENT_PIPE"

// ownedChildDeathSignal is whether a child is signalled by the kernel when its
// parent dies; a test proving the pipe alone turns it off.
var ownedChildDeathSignal = true

// startOwnedChild starts cmd as a child the test owns. When the test ends its
// whole process group is killed, so whatever the child started goes too.
func startOwnedChild(t testing.TB, cmd *osexec.Cmd) {
	t.Helper()
	ownChild(cmd, ownedChildDeathSignal)
	var keep *os.File
	if runtime.GOOS != "windows" {
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.ExtraFiles = append(cmd.ExtraFiles, read)
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, testParentPipeEnv+"="+strconv.Itoa(2+len(cmd.ExtraFiles)))
		defer read.Close()
		keep = write
	}
	if err := cmd.Start(); err != nil {
		if keep != nil {
			_ = keep.Close()
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		killOwnedChild(cmd.Process)
		if keep != nil {
			_ = keep.Close()
		}
	})
}

// leaveWithTestParent ends this process when the parent that started it
// through [startOwnedChild] goes: the parent never writes its pipe, so the
// read returns only when every writer, the parent, has closed it.
func leaveWithTestParent() {
	// Read once and cleared: a child this process starts inherits its
	// environment but not this pipe, and must not mistake its own fd for it.
	n, err := strconv.Atoi(os.Getenv(testParentPipeEnv))
	os.Unsetenv(testParentPipeEnv)
	if err != nil || n < 3 {
		return
	}
	parent := os.NewFile(uintptr(n), "test parent")
	if parent == nil {
		return
	}
	go func() {
		_, _ = io.Copy(io.Discard, parent)
		os.Exit(3)
	}()
}
