package inventory

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Probes is data, not code: tool name -> arguments that make it print its
// version. A tool absent from the table is recorded by binary hash alone.
type Probes map[string][]string

// DefaultProbes covers the tools most cells use.
var DefaultProbes = Probes{
	"node":         {"--version"},
	"npm":          {"--version"},
	"pnpm":         {"--version"},
	"yarn":         {"--version"},
	"bun":          {"--version"},
	"python":       {"--version"},
	"python3":      {"--version"},
	"uv":           {"--version"},
	"pip":          {"--version"},
	"go":           {"version"},
	"cargo":        {"--version"},
	"rustc":        {"--version"},
	"ruby":         {"--version"},
	"git":          {"--version"},
	"psql":         {"--version"},
	"postgres":     {"--version"},
	"redis-server": {"--version"},
	"mysqld":       {"--version"},
}

const probeTimeout = 5 * time.Second

// Prober prints the version of the binary at path, or "" when it cannot.
type Prober func(path string, args []string) string

// execProbe runs the binary with its version arguments; the first output line
// is the version string.
func execProbe(path string, args []string) string {
	line, _ := runProbe(path, args)
	return line
}

// runProbe is execProbe that also says when the probe never got to run.
//
// THE SECOND VALUE IS NOT THE TOOL'S ANSWER. It is non-nil only when the child
// process could not be started at all (the computer was out of file
// descriptors, processes or memory, or the file cannot be executed), so the tool
// was never asked. A tool that printed something, printed nothing, exited
// non-zero or was killed at its own deadline has answered, and the answer is
// "" or its first line with a nil error, as it always was.
func runProbe(path string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output() //codeaf:plumbing version probe of a binary the executor already ran
	if err != nil {
		return "", neverLaunched(ctx, err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line), nil
}

// neverLaunched keeps err only when it says the child was never started: not
// the tool's own ending (exit status or signal) and not the probe's deadline.
func neverLaunched(ctx context.Context, err error) error {
	var ended *exec.ExitError
	if errors.As(err, &ended) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return nil
	}
	return err
}

// Version prints the version line of the binary at path using the default
// probe for name, or "" when the tool has no probe or does not answer.
func Version(name, path string) string {
	line, _ := VersionOrLaunchError(name, path)
	return line
}

// VersionOrLaunchError is Version that also returns the error when the probe
// could not be started, so a caller that asks many at once can ask that one
// again by itself once the rest have ended. The error is nil for a tool that
// answered in any way, including by failing or timing out, and for a name with
// no probe.
func VersionOrLaunchError(name, path string) (string, error) {
	args, ok := DefaultProbes[name]
	if !ok {
		return "", nil
	}
	return runProbe(path, args)
}
