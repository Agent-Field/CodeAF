package main

import "syscall"

// setDeathSignal has the kernel kill the child when the parent dies.
func setDeathSignal(attr *syscall.SysProcAttr) { attr.Pdeathsig = syscall.SIGKILL }
