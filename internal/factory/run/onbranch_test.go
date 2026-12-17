package run

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// TestACopyOfTheFolderThatMovedItsHEADIsPutBackOnTheBranch replays job 36 on
// factory-playground#1: a step copied the job's worktree into scratch and ran
// `git checkout <base>` in the copy, which detached the job's own folder; the
// work was then committed on that detached HEAD. The next read of the folder
// puts it back on its branch with the work, and the run's starting point is
// still the pinned base, so the change reads as the run's own.
func TestACopyOfTheFolderThatMovedItsHEADIsPutBackOnTheBranch(t *testing.T) {
	checkout := gitRig(t)
	w := NewWorkdirs(filepath.Join(t.TempDir(), "work"), ExecGit{})
	var logs []string
	w.Log = func(_ factory.Item, line string) { logs = append(logs, line) }
	it := wdItem()
	dir, err := w.For(it, checkout)
	if err != nil {
		t.Fatal(err)
	}
	base, err := changeBase(dir, it)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ledger.go"), []byte("package ledger\n// fixed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The step's copy shares the folder's git state: a checkout there detaches
	// the job's own folder.
	if _, err := exec.LookPath("cp"); err != nil {
		t.Skip("no cp on this machine")
	}
	cp := filepath.Join(t.TempDir(), "baseline-copy")
	if out, err := exec.Command("cp", "-R", dir, cp).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v\n%s", err, out)
	}
	mustGit(t, cp, "checkout", "-q", base)
	if got := mustGit(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Fatalf("the copy's checkout did not detach the folder (it is on %q); the replay no longer shows the defect", got)
	}
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "work committed while detached")
	work := mustGit(t, dir, "rev-parse", "HEAD")

	again, err := w.For(it, checkout)
	if err != nil || again != dir {
		t.Fatalf("For = %q, %v; want the folder put back", again, err)
	}
	branch := w.Branch(it)
	if got := mustGit(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != branch {
		t.Fatalf("the folder is on %q, want %q", got, branch)
	}
	if got := mustGit(t, dir, "rev-parse", "refs/heads/"+branch); got != work {
		t.Fatalf("the branch is at %s, want the work %s", got, work)
	}
	if again, err := changeBase(dir, factory.Item{Kind: factory.KindIssue}); err != nil || again != base {
		t.Fatalf("the run's start = %q, %v; want the pinned %s", again, err, base)
	}
	change, err := readChange(dir, base)
	if err != nil || len(change.Files) != 1 {
		t.Fatalf("change = %+v, %v; want the one fixed file", change, err)
	}
	if len(logs) == 0 || !strings.Contains(logs[len(logs)-1], "back on "+branch) {
		t.Errorf("logs = %q, want a line saying the folder was put back", logs)
	}
}

// TestAFolderThatCannotGoBackWithoutLosingWorkIsRefused: when HEAD and the
// branch have each moved on, nothing is moved and the round is refused with a
// sentence that names the branch and the commit.
func TestAFolderThatCannotGoBackWithoutLosingWorkIsRefused(t *testing.T) {
	checkout := gitRig(t)
	w := NewWorkdirs(filepath.Join(t.TempDir(), "work"), ExecGit{})
	it := wdItem()
	dir, err := w.For(it, checkout)
	if err != nil {
		t.Fatal(err)
	}
	branch := w.Branch(it)
	base := mustGit(t, dir, "rev-parse", "HEAD")
	mustGit(t, dir, "checkout", "-q", "--detach")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "a.go")
	mustGit(t, dir, "commit", "-q", "-m", "on the detached HEAD")
	head := mustGit(t, dir, "rev-parse", "HEAD")
	// The branch moves on its own, elsewhere.
	other := mustGit(t, checkout, "commit-tree", "-p", base, "-m", "on the branch", mustGit(t, checkout, "rev-parse", base+"^{tree}"))
	mustGit(t, checkout, "update-ref", "refs/heads/"+branch, other)

	_, err = w.For(it, checkout)
	var off OffBranch
	if !errors.As(err, &off) || !strings.Contains(err.Error(), branch) || !strings.Contains(err.Error(), shortSHA(head)) {
		t.Fatalf("For = %v; want a refusal naming %s and %s", err, branch, shortSHA(head))
	}
	if got := mustGit(t, dir, "rev-parse", "HEAD"); got != head {
		t.Fatalf("the folder moved to %s", got)
	}
	if got := mustGit(t, checkout, "rev-parse", "refs/heads/"+branch); got != other {
		t.Fatalf("the branch moved to %s", got)
	}
}

// TestAFolderLeftOnAnOlderCommitGoesBackWhenClean: a step that left the
// folder on one of the branch's own commits (a bisect) loses nothing by going
// back; with uncommitted changes it is refused instead.
func TestAFolderLeftOnAnOlderCommitGoesBackWhenClean(t *testing.T) {
	checkout := gitRig(t)
	w := NewWorkdirs(filepath.Join(t.TempDir(), "work"), ExecGit{})
	it := wdItem()
	dir, err := w.For(it, checkout)
	if err != nil {
		t.Fatal(err)
	}
	branch := w.Branch(it)
	older := mustGit(t, dir, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "b.go")
	mustGit(t, dir, "commit", "-q", "-m", "newer")
	tip := mustGit(t, dir, "rev-parse", "HEAD")
	mustGit(t, dir, "checkout", "-q", older)

	if _, err := w.For(it, checkout); err != nil {
		t.Fatalf("For = %v; a clean folder on an older commit goes back", err)
	}
	if got := mustGit(t, dir, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("the folder is at %s, want the branch tip %s", got, tip)
	}

	mustGit(t, dir, "checkout", "-q", older)
	if err := os.WriteFile(filepath.Join(dir, "ledger.go"), []byte("package ledger\n// edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var off OffBranch
	if _, err := w.For(it, checkout); !errors.As(err, &off) {
		t.Fatalf("For = %v; a dirty folder behind %s is refused", err, branch)
	}
}

// TestAnIssueRunNeverStartsFromADetachedHEAD: with no pin to read, a
// detached folder is not taken as the run's starting point.
func TestAnIssueRunNeverStartsFromADetachedHEAD(t *testing.T) {
	dir := gitRig(t)
	mustGit(t, dir, "checkout", "-q", "--detach")
	if base, err := changeBase(dir, factory.Item{ID: 1, Num: 1, Kind: factory.KindIssue}); err == nil {
		t.Fatalf("changeBase = %q; want a refusal", base)
	}
}

func TestBranchRecoveryPreservesIgnoredLocalFiles(t *testing.T) {
	checkout := gitRig(t)
	w := NewWorkdirs(filepath.Join(t.TempDir(), "work"), ExecGit{})
	it := wdItem()
	dir, err := w.For(it, checkout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("local.conf\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", ".gitignore")
	mustGit(t, dir, "commit", "-q", "-m", "ignore local settings")
	older := mustGit(t, dir, "rev-parse", "HEAD")
	file := filepath.Join(dir, "local.conf")
	if err := os.WriteFile(file, []byte("tracked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "-f", "local.conf")
	mustGit(t, dir, "commit", "-q", "-m", "track settings")
	mustGit(t, dir, "checkout", "-q", "--detach", older)
	if err := os.WriteFile(file, []byte("private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if dirty := mustGit(t, dir, "status", "--porcelain"); dirty != "" {
		t.Fatalf("the conflicting file must be ignored: %s", dirty)
	}

	var off OffBranch
	if _, err := w.For(it, checkout); !errors.As(err, &off) {
		t.Errorf("recovery should have refused the conflicting checkout: %v", err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "private\n" {
		t.Errorf("recovery replaced the ignored file: %q, %v", got, err)
	}
	if got := mustGit(t, dir, "rev-parse", "HEAD"); got != older {
		t.Errorf("HEAD moved from %s to %s", older, got)
	}
}
