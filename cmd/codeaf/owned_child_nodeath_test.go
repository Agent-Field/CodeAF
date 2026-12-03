//go:build unix && !linux

package main

import "syscall"

// setDeathSignal does nothing where the kernel has no parent-death signal;
// the parent's pipe ([leaveWithTestParent]) and the group kill still hold.
func setDeathSignal(*syscall.SysProcAttr) {}
