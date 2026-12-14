package run

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// gitIn runs git in dir from a step's goroutine, where t.Fatal may not be
// called, with a committer of its own.
func gitIn(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", errors.New(strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// TestARebaseAnswerRebasesTheJobBranchOntoTheRemoteDefault is the dogfood
// run's job 2 (t-kg7c): Plan found the branch on a pre-merge base and asked;
// the answer was "fetch + rebase onto origin/main", and the step, which may not
// run git plumbing, copied main's files in as a 'base' commit instead. THE
// FACTORY CARRIES THAT ANSWER OUT ITSELF: it fetches, rebases the job's branch
// onto the remote default's current head, and tells the step it did. The
// branch then holds origin/main's head as an ancestor, its own commit on top,
// and nothing copied.
func TestARebaseAnswerRebasesTheJobBranchOntoTheRemoteDefault(t *testing.T) {
	seed := gitRig(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	mustGit(t, "", "init", "-q", "--bare", "-b", "main", bare)
	mustGit(t, seed, "remote", "add", "origin", bare)
	mustGit(t, seed, "push", "-q", "origin", "main")
	checkout := filepath.Join(t.TempDir(), "checkout")
	mustGit(t, "", "clone", "-q", bare, checkout)

	talk := newFakeTalk()
	got := make(chan string, 1)
	plan := ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
		// The step's own work on the branch, made before it noticed.
		if err := os.WriteFile(filepath.Join(job.Dir, "m2.txt"), []byte("tug\n"), 0o600); err != nil {
			return factory.StageResult{}, err
		}
		if _, err := gitIn(job.Dir, "add", "m2.txt"); err != nil {
			return factory.StageResult{}, err
		}
		if _, err := gitIn(job.Dir, "commit", "-q", "-m", "M2 plan"); err != nil {
			return factory.StageResult{}, err
		}
		said, err := job.Ask(ctx, factory.Asked{Question: "M2 branch has no M1 scaffold", Options: []string{"fetch + rebase onto origin/main", "copy the M1 files in"}})
		if err != nil {
			return factory.StageResult{}, err
		}
		got <- said
		return done(said), nil
	})
	g, _ := managed(t, map[factory.StageKind]Executor{factory.StageChat: plan}, talk, time.Hour)
	w := NewWorkdirs(filepath.Join(t.TempDir(), "work"), ExecGit{})
	g.r.opts.Workdir = func(it factory.Item) (string, error) { return w.For(it, checkout) }
	g.r.opts.Inbox = func(context.Context, factory.Item, factory.Asked) (InboxReply, error) {
		return InboxReply{Answer: "fetch + rebase onto origin/main"}, nil
	}
	id := g.add("M2 core loop", chat("plan"))
	it, err := g.st.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	// The job's worktree was cut before PR #1 merged.
	dir, err := w.For(it, checkout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, "m1.txt"), []byte("scaffold\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, seed, "add", "m1.txt")
	mustGit(t, seed, "commit", "-q", "-m", "Merge PR #1: M1 scaffold")
	mustGit(t, seed, "push", "-q", "origin", "main")
	merged := mustGit(t, seed, "rev-parse", "HEAD")

	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	var said string
	select {
	case said = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the step was never answered")
	}
	if !strings.Contains(said, "rebased") || !strings.Contains(said, "origin/main") {
		t.Errorf("the step was told %q; want it told the branch was rebased onto origin/main", said)
	}
	if _, err := gitIn(dir, "merge-base", "--is-ancestor", merged, "HEAD"); err != nil {
		t.Errorf("origin/main's head %s is not an ancestor of the job's branch", merged)
	}
	if got := mustGit(t, dir, "show", "-s", "--format=%cn <%ce>"); got != "codeaf <codeaf@users.noreply.github.com>" {
		t.Fatalf("rebase committer = %q", got)
	}
	if own := mustGit(t, dir, "log", "--format=%s", merged+"..HEAD"); own != "M2 plan" {
		t.Errorf("the branch's own commits over origin/main are %q, want only the step's M2 plan", own)
	}
	saved := g.waitState(id, factory.StateLanded)
	if saved.ChangeBase != merged {
		t.Errorf("the job's change base is %s, want origin/main's head %s so main's files are not counted as the job's", saved.ChangeBase, merged)
	}
	if saved.Change != nil {
		for _, f := range saved.Change.Files {
			if f.Path == "m1.txt" {
				t.Errorf("main's m1.txt is counted in the job's change: %+v", saved.Change.Files)
			}
		}
	}
}

// TestAPublishThatWouldConflictWithTheDefaultAsksInstead: before a new pull
// request is opened, the factory fetches the remote default and checks the
// approved head merges with it. One that conflicts is never pushed: the job
// lands again with the code and the files, for the person to decide.
func TestAPublishThatWouldConflictWithTheDefaultAsksInstead(t *testing.T) {
	g := newPublishRig(t, factory.Item{Num: 12, Kind: factory.KindIssue, Repo: "acme/api", Title: "Fix it"})
	checkout := mustGit(t, g.dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	checkout = filepath.Dir(checkout)
	if err := os.WriteFile(filepath.Join(checkout, "ledger.go"), []byte("package ledger\n\nconst fixed = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, checkout, "commit", "-q", "-am", "main moved")
	mustGit(t, checkout, "push", "-q", "origin", "main")
	mustGit(t, g.bare, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := g.r.Publish(g.id, testTrailer); err != nil {
		t.Fatal(err)
	}
	it := g.settle(t)
	if it.State != factory.StateLanded || len(g.src.got) != 0 {
		t.Fatalf("a conflicting publish went ahead: %s %+v", it.State, g.src.got)
	}
	if it.PublishStatus == nil || it.PublishStatus.Code != "conflicts_with_default" || !strings.Contains(it.PublishStatus.Detail, "ledger.go") {
		t.Fatalf("publish status = %+v", it.PublishStatus)
	}
	if branches := mustGit(t, g.bare, "branch", "--list", "factory/*"); branches != "" {
		t.Fatalf("the conflicting branch was pushed: %q", branches)
	}
}
