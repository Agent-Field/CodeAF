package inventory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A version probe has two ways to come back empty: the tool answered with
// nothing (it failed, it printed nothing, its own deadline killed it), or the
// child process was never started. Only the second may be asked again, and the
// callers that ask many probes at once need to tell them apart.

func scriptTool(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixtures are shell scripts")
	}
	path := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// CONTRACT: a tool that answers in any way is an answer, with no launch error;
// the version line is as it always was.
func TestVersionOrLaunchErrorIsNilForEveryWayAToolAnswers(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"prints":           {"#!/bin/sh\necho v22.1.0\necho second", "v22.1.0"},
		"prints nothing":   {"#!/bin/sh\nexit 0", ""},
		"fails":            {"#!/bin/sh\necho v22.1.0\nexit 3", ""},
		"killed by itself": {"#!/bin/sh\nkill -9 $$", ""},
	} {
		t.Run(name, func(t *testing.T) {
			path := scriptTool(t, tc.body)
			got, err := VersionOrLaunchError("node", path)
			if err != nil || got != tc.want {
				t.Fatalf("version %q, error %v; want %q and no error", got, err, tc.want)
			}
			if v := Version("node", path); v != tc.want {
				t.Fatalf("Version = %q, want %q", v, tc.want)
			}
		})
	}
	if v, err := VersionOrLaunchError("jq", "/does/not/matter"); v != "" || err != nil {
		t.Fatalf("a name with no probe: %q, %v", v, err)
	}
}

// CONTRACT: a program the kernel cannot start is a launch error, and Version
// still says "" for it, as before.
func TestVersionOrLaunchErrorSaysWhenTheChildNeverStarted(t *testing.T) {
	path := scriptTool(t, "#!/nonexistent/interpreter\n")
	got, err := VersionOrLaunchError("node", path)
	if err == nil || got != "" {
		t.Fatalf("version %q, error %v; want no version and a launch error", got, err)
	}
	if v := Version("node", path); v != "" {
		t.Fatalf("Version = %q, want empty", v)
	}
	notExecutable := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\necho 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VersionOrLaunchError("node", notExecutable); err == nil {
		t.Fatal("a file that cannot be run is a launch error")
	}
}

// CONTRACT: the probe's own deadline is an answer, not a launch error, even
// when the process had already gone by the time the error was read; and the
// tool's own exit status is one. Fabricated errors, so it costs no five seconds.
func TestNeverLaunchedKeepsOnlyAChildThatDidNotStart(t *testing.T) {
	expired, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-expired.Done()
	live := context.Background()
	if runtime.GOOS == "windows" {
		t.Skip("the exit status is made by a shell")
	}
	exitErr := exec.Command("/bin/sh", "-c", "exit 1").Run()
	var ee *exec.ExitError
	if !errors.As(exitErr, &ee) {
		t.Fatalf("fixture: %v is not an exit error", exitErr)
	}
	launch := &os.PathError{Op: "fork/exec", Path: "/x", Err: errors.New("too many open files")}
	for name, tc := range map[string]struct {
		ctx  context.Context
		err  error
		keep bool
	}{
		"exit status":                 {live, exitErr, false},
		"deadline, process was gone":  {expired, context.DeadlineExceeded, false},
		"deadline, in the error only": {live, context.DeadlineExceeded, false},
		"killed after the deadline":   {expired, exitErr, false},
		"no descriptor for the pipe":  {live, launch, true},
		"fork refused":                {live, errors.New("fork/exec /x: resource temporarily unavailable"), true},
	} {
		if got := neverLaunched(tc.ctx, tc.err); (got != nil) != tc.keep {
			t.Errorf("%s: neverLaunched = %v, keep want %v", name, got, tc.keep)
		}
	}
}
