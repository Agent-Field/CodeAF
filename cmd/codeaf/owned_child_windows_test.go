package main

import (
	"os"
	osexec "os/exec"
)

// ownChild has nothing to add on Windows: the child is killed by handle.
func ownChild(*osexec.Cmd, bool) {}

// killOwnedChild kills the child.
func killOwnedChild(process *os.Process) {
	if process != nil {
		_ = process.Kill()
	}
}
