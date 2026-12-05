package inventory

import (
	"syscall"
	"testing"
)

// CONTRACT, against the real failure: when the computer has no file descriptor
// left for the child's pipe, the probe says the child never started, rather than
// answering with an empty version. Only a test that takes the descriptors away
// can say it. The limit is lowered for the one call and put back at once; nothing
// else in this package runs beside it, because no test here is parallel.
func TestVersionOrLaunchErrorWhenTheProcessIsOutOfDescriptors(t *testing.T) {
	path := scriptTool(t, "#!/bin/sh\necho v22.1.0\n")
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &old); err != nil {
		t.Skipf("cannot read the descriptor limit: %v", err)
	}
	low := syscall.Rlimit{Cur: 3, Max: old.Max}
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &low); err != nil {
		t.Skipf("cannot lower the descriptor limit: %v", err)
	}
	got, err := VersionOrLaunchError("node", path)
	if restore := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &old); restore != nil {
		t.Fatalf("could not put the descriptor limit back: %v", restore)
	}
	if err == nil || got != "" {
		t.Fatalf("version %q, error %v with no descriptor to spare; want no version and a launch error", got, err)
	}
	if v, err := VersionOrLaunchError("node", path); err != nil || v != "v22.1.0" {
		t.Fatalf("after the limit was restored: %q, %v", v, err)
	}
}
