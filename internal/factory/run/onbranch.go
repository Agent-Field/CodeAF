package run

import (
	"fmt"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A JOB'S FOLDER STAYS ON ITS OWN BRANCH ─────────────────────────────────
//
// On 2026-12-15 a review step copied its job's worktree into the scratch
// folder with `cp -R` and ran `git checkout <base>` in the copy. A copy's .git
// file still names the worktree's own git state, so the job's checkout left
// its branch. The approved work was then committed on a detached HEAD and the
// branch stayed at the base. Brought back, the next run took that HEAD as the
// commit it started from ([changeBase]), found no change from it, and refused
// Write six rounds running (factory-playground#1, job 36).
//
// So every time a round or the landing reads the folder ([Workdirs.For]), a
// detached HEAD is put back on the job's branch when that loses nothing:
//
//   - the branch's tip is HEAD, or one of HEAD's ancestors (the branch moves
//     forward to HEAD, keeping commits made while detached);
//   - HEAD is one of the tip's ancestors and nothing is uncommitted (a step
//     that left the folder on an older commit, as a bisect may);
//   - the branch is gone (it is made again at HEAD).
//
// Anything else refuses the folder with what was found ([OffBranch]), so the
// round fails with a sentence a person can act on instead of working on, or
// committing to, the wrong commit.

// OffBranch is a job's folder that is not on the job's branch and cannot be
// put back on it without losing work.
type OffBranch struct {
	Ref, Branch, Head, Why string
}

func (e OffBranch) Error() string {
	return fmt.Sprintf("the folder of %s is not on its branch %s (it is at %s): %s. Put it back on %s, or drop the job and start it again", e.Ref, e.Branch, shortSHA(e.Head), e.Why, e.Branch)
}

// keepOnBranch puts dir back on the job's branch when HEAD is detached and
// that loses nothing, and answers an [OffBranch] when it would. A folder on
// any branch is left as it is: a job from an earlier release may be on a
// branch named the older way ([Workdirs.ownBranch]).
func (w *Workdirs) keepOnBranch(it factory.Item, dir string) error {
	if cur, err := w.git.Run(dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && strings.TrimSpace(cur) != "" {
		return nil
	}
	head, err := w.git.Run(dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return fmt.Errorf("could not read the folder of %s: %s", it.Ref(), lastLine(err.Error()))
	}
	head = strings.TrimSpace(head)
	branch := w.ownBranch(it)
	off := func(why string) error { return OffBranch{Ref: it.Ref(), Branch: branch, Head: head, Why: why} }
	checkout := func(args ...string) error {
		// A clean status can still hide an ignored file the tip tracks.
		if _, err := w.git.Run(dir, append([]string{"checkout", "-q", "--no-overwrite-ignore"}, args...)...); err != nil {
			return off(lastLine(err.Error()))
		}
		return nil
	}
	tip, err := w.git.Run(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	tip = strings.TrimSpace(tip)
	switch {
	case err != nil || tip == "":
		if e := checkout("-b", branch); e != nil {
			return e
		}
	case tip == head:
		if e := checkout(branch); e != nil {
			return e
		}
	case w.ancestor(dir, tip, head):
		// `branch -f` refuses a branch another worktree has checked out, so
		// someone else's folder never moves under them.
		if _, err := w.git.Run(dir, "branch", "-f", branch, head); err != nil {
			return off(lastLine(err.Error()))
		}
		if e := checkout(branch); e != nil {
			return e
		}
	case w.ancestor(dir, head, tip):
		if dirty, err := w.git.Run(dir, "status", "--porcelain"); err != nil || strings.TrimSpace(dirty) != "" {
			return off("it is behind the branch and has uncommitted changes")
		}
		if e := checkout(branch); e != nil {
			return e
		}
	default:
		return off("it and the branch have each moved on, so putting it back would lose commits")
	}
	if w.Log != nil {
		w.Log(it, "the folder had left its branch at "+shortSHA(head)+"; it is back on "+branch)
	}
	return nil
}

// ancestor says a is b or one of b's ancestors.
func (w *Workdirs) ancestor(dir, a, b string) bool {
	_, err := w.git.Run(dir, "merge-base", "--is-ancestor", a, b)
	return err == nil
}
