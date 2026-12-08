//go:build !windows

package processgroup

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func ConfigureDetached(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func Configured(cmd *exec.Cmd) bool {
	return cmd.SysProcAttr != nil && (cmd.SysProcAttr.Setpgid || cmd.SysProcAttr.Setsid)
}

func Terminate(pid int) error {
	return groupSignal(pid, syscall.SIGTERM)
}

func Kill(pid int) error {
	return groupSignal(pid, syscall.SIGKILL)
}

func groupSignal(pid int, signal syscall.Signal) error {
	groupErr := syscall.Kill(-pid, signal)
	if groupErr == nil || errors.Is(groupErr, syscall.ESRCH) {
		return nil
	}
	leaderErr := syscall.Kill(pid, signal)
	if leaderErr == nil || errors.Is(leaderErr, syscall.ESRCH) {
		return nil
	}
	return leaderErr
}

func Alive(pid int) bool {
	err := syscall.Kill(-pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func ProcessAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func ReapExitedChild(pid int) bool {
	var status syscall.WaitStatus
	waited, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
	return err == nil && waited == pid
}

func SetPriority(pid, priority int) {
	_ = syscall.Setpriority(syscall.PRIO_PGRP, pid, priority)
}

// Start launches the configured command and records its group for the signal
// guard before the caller can reap the leader.
func Start(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	if attr := cmd.SysProcAttr; attr != nil && (attr.Setsid || attr.Setpgid && attr.Pgid == 0) {
		rememberSignalGroup(cmd.Process.Pid, OwnershipMarkers(cmd.Environ()))
	}
	return nil
}

// WaitEmpty is a Windows ownership barrier. POSIX callers retain their existing
// process-group and waiter rules.
func WaitEmpty(int, time.Duration) error { return nil }

// KillChild preserves child-only cancellation for inherited POSIX groups.
func KillChild(process *os.Process) error { return process.Kill() }
