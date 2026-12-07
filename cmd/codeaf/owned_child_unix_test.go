//go:build unix

package main

import (
	"os"
	osexec "os/exec"
	"syscall"
)

// ownChild puts cmd in a process group of its own, so killing that group
// reaches whatever it started, and asks the kernel to kill it when its parent
// dies where the kernel can ([setDeathSignal]).
func ownChild(cmd *osexec.Cmd, deathSignal bool) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if deathSignal {
		setDeathSignal(cmd.SysProcAttr)
	}
}

// killOwnedChild kills the child's whole process group.
func killOwnedChild(process *os.Process) {
	if process == nil {
		return
	}
	_ = syscall.Kill(-process.Pid, syscall.SIGKILL)
	_ = process.Kill()
}
