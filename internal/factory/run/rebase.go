package run

// ── THE FACTORY KEEPS A JOB'S BRANCH ON THE REMOTE'S DEFAULT HEAD ──────────
//
// A STEP NEVER DOES THE GIT FOR THIS. In the dogfood run a Plan step found its
// branch cut before the previous pull request merged, asked, and was answered
// "fetch + rebase onto origin/main"; the step (which may not fetch or run git
// plumbing in an unattended run) copied main's files in as a 'base' commit
// instead, and the pull request conflicted with main. So:
//
//   - an answer to a step's question that asks for a rebase onto the remote's
//     default branch ([rebaseAsked]) is carried out by the factory before the
//     step reads it ([RebaseOntoDefault]): fetch, rebase the job's branch onto
//     `origin/<default>`, move the job's change base there, and tell the step
//     what was done, or why not (a conflict aborts and leaves the branch as it
//     was);
//   - before a new pull request is pushed, the approved head is checked to
//     merge cleanly with the freshly fetched default head
//     ([checkMergesWithDefault]). A conflict publishes nothing and lands the
//     job again with the files named ([publish.CodeConflictsWithDefault]), for
//     the person to send back. Publishing never rebases: consent is bound to
//     the approved commit, and a rebase would publish a commit nobody approved.
//
// THE ANSWER IS READ BY A FIXED RULE, NOT A MODEL. A step's options are its own
// words, so there is no structured kind to read: the answer must say "rebase"
// followed by "onto" or "on" and a target, with no "don't", "do not", "no",
// "not", "never", "without" or "instead of" just before "rebase". The target
// must be the remote's default branch, by name (`main`, `origin/main`) or as
// "the default branch"; a rebase onto any other branch is not done and the
// step is told so.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
)

var (
	rebaseOnto = regexp.MustCompile(`(?i)\brebas(?:e|ing)\b(?:\s+(?:it|this|the|branch|job's|job|work))*\s+(?:onto|on\s+top\s+of|on)\s+(?:the\s+)?(?:latest\s+|current\s+)?([A-Za-z0-9._/-]+)`)
	rebaseNot  = regexp.MustCompile(`(?i)\b(?:don'?t|do\s+not|no|not|never|without|instead\s+of)\s+(?:\S+\s+){0,2}rebas`)
)

// rebaseAsked answers the branch words asks the job's branch be rebased onto,
// and whether they ask for one at all ([rebaseOnto], [rebaseNot]).
func rebaseAsked(words string) (string, bool) {
	if rebaseNot.MatchString(words) {
		return "", false
	}
	m := rebaseOnto.FindStringSubmatch(words)
	if m == nil {
		return "", false
	}
	return strings.TrimRight(m[1], "."), true
}

// rebaseTargetIs says whether target names the remote's default branch name.
func rebaseTargetIs(target, name string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	n := strings.ToLower(name)
	return t == n || t == "origin/"+n || t == "default" || t == "origin" || t == "origin/head"
}

// RebaseOntoDefault fetches the remote's default branch and rebases dir's
// branch onto its head, committing as handle. target is the branch the answer
// named ([rebaseAsked]). It answers the new base commit and a sentence for the
// step. A branch already on the head is left as it is; a folder with
// uncommitted changes, a target that is not the default and a conflict are
// errors, and the branch is left exactly as it was.
func RebaseOntoDefault(git Git, dir, target, handle string) (base, said string, err error) {
	ref, name, ok, err := FetchDefault(git, dir)
	if err != nil {
		return "", "", fmt.Errorf("could not fetch the default branch, so nothing was rebased: %s", lastLine(err.Error()))
	}
	if !ok {
		return "", "", errors.New("this job's repository has no remote, so there is nothing to rebase onto")
	}
	if !rebaseTargetIs(target, name) {
		return "", "", fmt.Errorf("the factory rebases a job's branch only onto origin/%s, not %s, so nothing was rebased", name, target)
	}
	head, err := git.Run(dir, "rev-parse", ref)
	if err != nil {
		return "", "", err
	}
	head = strings.TrimSpace(head)
	if _, err := git.Run(dir, "merge-base", "--is-ancestor", head, "HEAD"); err == nil {
		return head, fmt.Sprintf("the factory fetched origin: this branch already holds origin/%s's head %s, so there was nothing to rebase", name, shortSHA(head)), nil
	}
	if status, err := git.Run(dir, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		return "", "", fmt.Errorf("the folder has uncommitted changes, so the factory did not rebase onto origin/%s; commit them and ask again", name)
	}
	if handle == "" {
		handle = "codeaf"
	}
	if _, err := git.Run(dir, "-c", "user.name="+handle, "-c", "user.email="+handle+"@users.noreply.github.com", "rebase", "--quiet", head); err != nil {
		conflicted, _ := git.Run(dir, "diff", "--name-only", "--diff-filter=U")
		_, _ = git.Run(dir, "rebase", "--abort")
		files := strings.Join(strings.Fields(conflicted), ", ")
		if files == "" {
			files = lastLine(err.Error())
		}
		return "", "", fmt.Errorf("rebasing onto origin/%s conflicts in %s; the branch was left as it was", name, files)
	}
	// The job's change is counted from the new base from now on, so main's
	// own files never read as the job's ([changeBase] keeps it on the branch).
	if branch, err := git.Run(dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && strings.TrimSpace(branch) != "" {
		_, _ = git.Run(dir, "config", "--local", "branch."+strings.TrimSpace(branch)+".codeaf-change-base", head)
	}
	return head, fmt.Sprintf("the factory fetched origin and rebased this branch onto origin/%s (%s): its work is in the branch now, so never copy its files into a commit", name, shortSHA(head)), nil
}

// answerActs carries out what an answer to a step's question asks of the
// factory itself, and answers the words the step reads: the answer, then what
// was done. Only a rebase onto the remote's default branch is such an answer.
func (lp *floorLoop) answerActs(c *loopCtl, it factory.Item, dir, words string) string {
	target, ok := rebaseAsked(words)
	if !ok || strings.TrimSpace(dir) == "" || isPull(it) {
		return words
	}
	if it.PullRequest != nil {
		// A published branch is never rewritten: a push after a rebase would
		// be refused, and a force-push is never made. Its base comes in by
		// the Follow PR base sync instead.
		return words + saySep + "the factory does not rebase a branch already published as a pull request; the Follow PR base sync merges its base instead"
	}
	git := lp.r.opts.Git
	if git == nil {
		git = ExecGit{}
	}
	base, said, err := RebaseOntoDefault(git, dir, target, factory.NormalizeHandle(it.Person()))
	if err != nil {
		lp.say(c, "fail", "could not rebase: "+err.Error())
		return words + saySep + err.Error()
	}
	_ = lp.write(c, func(saved *factory.Item) error {
		saved.ChangeBase = base
		return nil
	})
	lp.say(c, "said", "rebased onto the remote default · "+shortSHA(base))
	return words + saySep + said
}

// checkMergesWithDefault refuses a publish whose head would conflict with the
// remote default branch's current head (`git merge-tree`), fetched first. A
// repository with no remote, or a remote with no branches, has nothing to
// conflict with.
func checkMergesWithDefault(git Git, dir, head string) error {
	ref, name, ok, err := FetchDefault(git, dir)
	if err != nil {
		return publish.Wrap(fmt.Errorf("could not fetch the default branch to check the change merges: %w", err), "push")
	}
	if !ok {
		return nil
	}
	out, err := git.Run(dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", ref, head)
	if err == nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 || !publish.ValidCommit(strings.TrimSpace(lines[0])) {
		return publish.Wrap(fmt.Errorf("could not check the change merges with origin/%s: %s", name, lastLine(err.Error())), "push")
	}
	files := strings.Join(lines[1:], ", ")
	return &publish.Error{Code: publish.CodeConflictsWithDefault, Detail: "conflicts with origin/" + name + " in " + files,
		Err: fmt.Errorf("the change conflicts with origin/%s in %s, so nothing was published", name, files)}
}
