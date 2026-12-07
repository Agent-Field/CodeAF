package main

import (
	"context"
	"os"
	osexec "os/exec"
	"strings"
	"testing"
	"time"
)

// THIS TEST BINARY IS NOT CODEAF. Started with a subcommand, as the clock
// starter once started it (`suite clock`), it ran its whole suite in the
// background with no deadline instead, and that suite opened windows that
// started more of it. Started with anything but test flags, it now says what
// it is and leaves at once.
func TestThisTestBinaryStartedAsASubcommandLeavesAtOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := osexec.CommandContext(ctx, os.Args[0], "clock")
	cmd.Env = append(os.Environ(), carriedChildEnv+"=")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("the test binary started as `clock` was still running after 30s: it ran its suite\n%s", tail(string(out), 2000))
	}
	if err == nil || strings.Contains(string(out), "=== RUN") || strings.Contains(string(out), "PASS") {
		t.Fatalf("the test binary started as `clock` = %v, want it to leave at once without running tests\n%s", err, tail(string(out), 2000))
	}
}
