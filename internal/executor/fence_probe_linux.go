//go:build linux

package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ProbeFenceMounts reports the first mount failure, or "" on success.
// Namespace creation alone can succeed even when the container's AppArmor
// profile denies every mount.
//
// AN ANSWER IS KEPT, A HICCUP IS NOT. Success and a mount the kernel refused
// inside the helper are this host's answer, measured once per process like
// Probe. A helper that could not be run at all (a busy node past the timeout)
// says nothing about the host, so it is asked again on the next step instead of
// refusing every factory step until the runner restarts.
func ProbeFenceMounts() string {
	fenceMounts.Lock()
	defer fenceMounts.Unlock()
	if fenceMounts.known {
		return fenceMounts.answer
	}
	answer, known := probeFenceMounts()
	if known {
		fenceMounts.answer, fenceMounts.known = answer, true
	}
	return answer
}

var fenceMounts struct {
	sync.Mutex
	known  bool
	answer string
}

const mountProbeArg = "probe-mounts"

// probeFenceMounts runs the helper's mount steps once. known is false when the
// helper itself could not be run, so the answer is not the host's.
func probeFenceMounts() (failure string, known bool) {
	dir, err := os.MkdirTemp("", "codeaf-fence-")
	if err != nil {
		return mountFailure("create mount probe directory", err), false
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/proc/self/exe") //codeaf:plumbing capability probe of the fence helper
	cmd.Args = []string{helperName, mountProbeArg}
	cmd.Dir = dir
	cmd.SysProcAttr = namespaceAttr(false)
	out, err := cmd.Output()
	if err != nil {
		return mountFailure("run mount probe", err), false
	}
	return strings.TrimSpace(string(out)), true
}

func mountFailure(op string, err error) string {
	var call *os.SyscallError
	if errors.As(err, &call) {
		op = call.Syscall
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return fmt.Sprintf("%s failed (%s): check AppArmor and seccomp profiles", op, unix.ErrnoName(errno))
	}
	return fmt.Sprintf("%s failed (%v): check AppArmor and seccomp profiles", op, err)
}

// The parent removes the scratch tree after the helper's namespace is gone.
// Use a scratch target even under /tmp, where fenceTmp would skip the bind.
func runMountProbe() string {
	if err := privateMounts(); err != nil {
		return mountFailure("mount / rprivate", err)
	}
	for _, name := range []string{"source", "target", "store", "store/job"} {
		if err := os.Mkdir(name, 0700); err != nil {
			return mountFailure("create mount target", err)
		}
	}
	if err := bindFolder("source", "target"); err != nil {
		return mountFailure("bind mount", err)
	}
	if err := fenceClose(&Fence{Reopened: []string{"store/job"}}, "store"); err != nil {
		return mountFailure("close store", err)
	}
	if err := remountReadOnly("target"); err != nil {
		return mountFailure("read-only bind remount", err)
	}
	return ""
}
