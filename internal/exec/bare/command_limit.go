package bare

import (
	"context"
	"os/exec"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/processgroup"
)

type commandLimitKey struct{}

// WithCommandLimit marks a bash call as running under a hard limit of seconds,
// for a worker nobody watches (a Factory step). The caller still caps the
// call's timeout at the limit; this tells bash what to do when it fires:
//
//   - END EVERYTHING THE COMMAND STARTED. Each process of the call carries
//     [processgroup.CommandMarkerEnv], so a child that left the process group
//     (setsid, a re-parented daemon, a headless browser's launcher) is found
//     too. It is sent SIGTERM with the group, given the marked tree's one-second
//     grace, then SIGKILL.
//   - SAY SO FIRST. The result's first line is [TimedOutLine] of the limit,
//     which is the line a step's transcript shows for the call.
//
// A model's own timeout under the limit keeps bash's ordinary ending.
func WithCommandLimit(ctx context.Context, seconds int) context.Context {
	if seconds <= 0 {
		return ctx
	}
	return context.WithValue(ctx, commandLimitKey{}, seconds)
}

func commandLimitFrom(ctx context.Context) int {
	seconds, _ := ctx.Value(commandLimitKey{}).(int)
	return seconds
}

// TimedOutLine is the first line of a call its hard limit ended, in whole
// minutes where the limit is one ("Timed out after 10 min"), else seconds.
func TimedOutLine(seconds int) string {
	if seconds >= 60 && seconds%60 == 0 {
		return "Timed out after " + strconv.Itoa(seconds/60) + " min"
	}
	return "Timed out after " + strconv.Itoa(seconds) + " s"
}

// endLimited ends a command its hard limit fired on: the marked tree is
// captured while its ancestry is intact, the group is sent SIGTERM at once,
// the tree is reaped (SIGTERM, grace, SIGKILL), and the group is sent SIGKILL
// last for a platform that cannot read another process's environment.
func endLimited(cmd *exec.Cmd, marker string) {
	if cmd.Process == nil {
		return
	}
	tree := processgroup.CaptureMarked(processgroup.CommandMarkerEnv, marker)
	_ = processgroup.Terminate(cmd.Process.Pid)
	tree.Reap()
	killProcessGroup(cmd)
}
