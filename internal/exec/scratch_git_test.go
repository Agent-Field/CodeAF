package exec

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/filelock"
)

// AN EXEC RUN LEAVES THE PERSON'S `git status` WITH ONLY WHAT THE WORKER CHANGED
// (#1758). The harness's own scratch lands inside --dir on this door, so the
// folders it writes are listed in the repository's exclude file. Each case below
// is a line of the contract: a fresh repository shows nothing after the three
// scratch folders are written; a person's own `.codeaf/` file still shows; a
// subfolder and a linked worktree are covered; a folder that is no repository is
// left alone; the person's own exclude lines are kept byte for byte and the
// call is idempotent; and a workspace whose scratch lives elsewhere writes
// nothing.
func TestWorkspaceGitScratch(t *testing.T) {
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "Fixture")
	t.Setenv("GIT_AUTHOR_EMAIL", "fixture@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Fixture")
	t.Setenv("GIT_COMMITTER_EMAIL", "fixture@example.invalid")

	write := func(t *testing.T, root, path, text string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(t *testing.T, path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	scratch := func(t *testing.T, root string) {
		t.Helper()
		write(t, root, ".codeaf/trace/x.trace.log", "trace")
		write(t, root, ".codeaf/jobs/j.log", "job log")
		write(t, root, ".obs/spill", "tool output")
	}
	status := func(t *testing.T, root, want string) {
		t.Helper()
		if got := scratchFixtureGit(t, root, "status", "--porcelain", "--untracked-files=all"); got != want {
			t.Fatalf("git status --porcelain = %q, want %q", got, want)
		}
	}
	workspaceAt := func(t *testing.T, root string) *Workspace {
		t.Helper()
		w, err := NewWorkspace(root)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	repo := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		scratchFixtureGit(t, root, "init", "-q", "--template=")
		return root
	}

	t.Run("only harness folders are hidden", func(t *testing.T) {
		root := repo(t)
		w := workspaceAt(t, root)
		w.KeepScratchOutOfGit()
		w.KeepScratchOutOfGit()
		scratch(t, root)
		status(t, root, "")
		exclude := read(t, filepath.Join(root, ".git", "info", "exclude"))
		for _, pattern := range []string{"/.codeaf/trace/", "/.codeaf/jobs/", "/.obs/"} {
			if got := strings.Count(exclude, pattern+"\n"); got != 1 {
				t.Errorf("exclude contains %q %d times, want once", pattern, got)
			}
		}
		write(t, root, ".codeaf/config.json", "{}")
		status(t, root, "?? .codeaf/config.json")
	})
	t.Run("subfolder patterns are anchored and literal", func(t *testing.T) {
		root := repo(t)
		sub := "nested"
		if runtime.GOOS != "windows" {
			sub = "#has[brackets]*?\\space "
		}
		child := filepath.Join(root, sub)
		workspaceAt(t, child).KeepScratchOutOfGit()
		scratch(t, child)
		status(t, root, "")
		write(t, root, ".codeaf/trace/own.log", "visible at the repository root")
		status(t, root, "?? .codeaf/trace/own.log")
	})
	t.Run("linked worktree uses the shared exclude", func(t *testing.T) {
		root := repo(t)
		write(t, root, "README", "base")
		scratchFixtureGit(t, root, "add", "README")
		scratchFixtureGit(t, root, "commit", "-qm", "base")
		linked := filepath.Join(t.TempDir(), "linked")
		scratchFixtureGit(t, root, "worktree", "add", "--detach", linked)
		if info, err := os.Stat(filepath.Join(linked, ".git")); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("linked .git = %v, %v, want a file", info, err)
		}
		workspaceAt(t, linked).KeepScratchOutOfGit()
		scratch(t, linked)
		status(t, linked, "")
		write(t, linked, "worker.txt", "visible edit")
		status(t, linked, "?? worker.txt")
	})
	t.Run("appends once and honors existing ignores", func(t *testing.T) {
		root := repo(t)
		exclude := ".git/info/exclude"
		const before = "# person's settings\r\n/private/\r\n/.codeaf/jobs/  \r\n /.codeaf/trace/  "
		write(t, root, exclude, before)
		write(t, root, ".gitignore", "/.obs/\n")
		w := workspaceAt(t, root)
		w.KeepScratchOutOfGit()
		path := filepath.Join(root, exclude)
		first := read(t, path)
		if want := before + "\n/.codeaf/trace/\n"; first != want {
			t.Errorf("exclude = %q, want %q", first, want)
		}
		scratch(t, root)
		status(t, root, "?? .gitignore")
		w.KeepScratchOutOfGit()
		if got := read(t, path); got != first {
			t.Fatalf("second call changed exclude to %q, want %q", got, first)
		}
	})
	t.Run("concurrent calls append each rule once", func(t *testing.T) {
		root := repo(t)
		start := make(chan struct{})
		var calls sync.WaitGroup
		for range 8 {
			w := workspaceAt(t, root)
			calls.Go(func() {
				<-start
				w.KeepScratchOutOfGit()
			})
		}
		close(start)
		calls.Wait()

		exclude := read(t, filepath.Join(root, ".git", "info", "exclude"))
		counts := make(map[string]int)
		for _, line := range strings.Split(exclude, "\n") {
			counts[line]++
		}
		for _, pattern := range []string{"/.codeaf/trace/", "/.codeaf/jobs/", "/.obs/"} {
			if got := counts[pattern]; got != 1 {
				t.Errorf("exclude contains %q %d times, want once", pattern, got)
			}
		}
		scratch(t, root)
		status(t, root, "")
	})
	t.Run("held exclude is left alone", func(t *testing.T) {
		root := repo(t)
		exclude := ".git/info/exclude"
		const before = "# person's settings\n"
		write(t, root, exclude, before)
		path := filepath.Join(root, exclude)
		holder, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer holder.Close()
		if err := filelock.Lock(holder, true, true); err != nil {
			t.Fatal(err)
		}
		workspaceAt(t, root).KeepScratchOutOfGit()
		if got := read(t, path); got != before {
			t.Errorf("held exclude = %q, want %q", got, before)
		}
	})
	t.Run("outside a repository", func(t *testing.T) {
		root := t.TempDir()
		workspaceAt(t, root).KeepScratchOutOfGit()
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 0 {
			t.Fatalf("non-repository contents = %v, %v", entries, err)
		}
	})
	t.Run("git is missing", func(t *testing.T) {
		root := repo(t)
		t.Setenv("PATH", t.TempDir())
		workspaceAt(t, root).KeepScratchOutOfGit()
		if _, err := os.Stat(filepath.Join(root, ".git", "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("exclude was changed without git: %v", err)
		}
	})
	t.Run("exclude cannot be written", func(t *testing.T) {
		root := repo(t)
		path := ".git/info/exclude/keep"
		write(t, root, path, "existing data")
		workspaceAt(t, root).KeepScratchOutOfGit()
		if got := read(t, filepath.Join(root, path)); got != "existing data" {
			t.Fatalf("existing data = %q", got)
		}
	})
	t.Run("scratch elsewhere", func(t *testing.T) {
		root := repo(t)
		workspaceAt(t, root).WithScratch(t.TempDir()).KeepScratchOutOfGit()
		if _, err := os.Stat(filepath.Join(root, ".git", "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("exclude was changed with scratch elsewhere: %v", err)
		}
	})
}

func scratchFixtureGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := osexec.Command("git", args...)
	command.Dir = root
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}
