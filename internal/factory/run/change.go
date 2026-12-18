package run

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
	"github.com/Agent-Field/codeaf/internal/gitpolicy"
)

// sayWriteUnchanged is why a write round that reported done is not done. It
// is the first line of that round's output, so the next round's brief and the
// question a person reads after the last round both say it.
const sayWriteUnchanged = factory.WriteUnchanged

// sayWriteNoneNeeded is what a write round that left no change is told next.
const sayWriteNoneNeeded = "Make the change in the checkout. If none is needed, report done: false and say why in output: the person can then go on with no change."

// unchangedWrite holds back a write round that reported done while the
// checkout has no change from the run's base. The write step is the one that
// changes the repository, so its done on a clean checkout is a shortfall
// found here, before test and review spend money on an unchanged tree. Every
// other step may finish without a change, and a checkout that cannot be read
// is never a reason to hold a round back.
func unchangedWrite(st factory.Stage, job Job, res factory.StageResult) factory.StageResult {
	// A model may quote a previous round's output. Always measure again.
	res.UnchangedWriteBase = ""
	if job.dirErr != nil || res.Checkpoint || !strings.EqualFold(stageLabel(st), writeStep) {
		return res
	}
	change, err := readChange(job.Dir, job.Item.ChangeBase)
	if err != nil || len(change.Files) > 0 {
		return res
	}
	// A ROUND THAT SAYS NONE IS NEEDED IS MARKED TOO, not only one that said
	// done: the mark is what lets the person go on with no change
	// ([factory.AcceptableStep]).
	if res.Done {
		res.Exit = 1
	}
	res.Done = false
	res.UnchangedWriteBase = job.Item.ChangeBase
	const lead = sayWriteUnchanged + "\n" + sayWriteNoneNeeded + "\n"
	res.Output = lead + strings.TrimPrefix(res.Output, lead)
	return res
}

// changeBase fixes the comparison before any round can commit its edits.
// The branch keeps the pin because Stop may revoke a worker's lease before
// its first report reaches the factory. A replacement must not pin the edited
// HEAD. A PR includes its existing change; other jobs start at their first HEAD.
func changeBase(dir string, it factory.Item) (string, error) {
	if it.ChangeBase != "" {
		return it.ChangeBase, nil
	}
	git := ExecGit{}
	branch, err := git.Run(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		branch = ""
	}
	branch = strings.TrimSpace(branch)
	// A DETACHED HEAD IS NEVER TAKEN AS THE START. The pin lives on the
	// branch, and a folder that left it ([Workdirs.keepOnBranch]) may hold the
	// earlier run's committed work at HEAD: pinning that would make the run's
	// own change read as none (factory-playground#1, job 36).
	if branch == "" && !isPull(it) {
		if _, err := git.Run(dir, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
			// Not a checkout at all (a folder repo, or no commit yet): no base,
			// as before.
			return "", nil
		}
		return "", fmt.Errorf("the folder of %s is not on its branch, so the commit its run started from cannot be read", it.Ref())
	}
	key := "branch." + branch + ".codeaf-change-base"
	if branch != "" {
		if base, err := git.Run(dir, "config", "--local", "--get", key); err == nil && base != "" {
			return base, nil
		}
	}
	var base string
	if isPull(it) {
		base, err = git.Run(dir, "merge-base", "HEAD", PullBase(it))
		if err != nil {
			base = ""
		}
	}
	if base == "" {
		base, err = git.Run(dir, "rev-parse", "HEAD")
		if err != nil {
			return "", nil
		}
	}
	if branch != "" && base != "" {
		if _, err := git.Run(dir, "config", "--local", key, base); err != nil {
			return "", fmt.Errorf("could not preserve the job's change base: %w", err)
		}
	}
	return base, nil
}

// A PR diff excludes changes that arrived through its base. The original
// ChangeBase still identifies the checkout for the pipeline's baseline tests.
func followChangeBase(git Git, dir string, it factory.Item) string {
	if it.PullRequest == nil || it.FollowUp == nil {
		return it.ChangeBase
	}
	base := it.FollowUp.BaseSyncSHA
	if base == "" {
		base = it.PullRequest.BaseSHA
	}
	if publish.ValidCommit(base) {
		common, err := git.Run(dir, "merge-base", "HEAD", base)
		if common = strings.TrimSpace(common); err == nil && publish.ValidCommit(common) {
			return common
		}
	}
	return it.ChangeBase
}

// readChange includes committed, staged, unstaged and untracked work. Git's
// NUL-separated output keeps tabs and newlines in a filename unambiguous.
func readChange(dir, base string) (*factory.Change, error) {
	if dir == "" || base == "" {
		return nil, fmt.Errorf("change worktree or base is unknown")
	}
	git := changeGit{}
	branch, err := git.Run(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		branch = ""
	}
	stats, err := git.Run(dir, "diff", "--no-ext-diff", "--no-renames", "--numstat", "-z", base, "--")
	if err != nil {
		return nil, err
	}
	statuses, err := git.Run(dir, "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", base, "--")
	if err != nil {
		return nil, err
	}
	files := map[string]factory.ChangedFile{}
	parts := strings.Split(statuses, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		status := map[string]string{"A": "added", "D": "removed", "M": "modified", "T": "modified"}[parts[i]]
		if status == "" {
			return nil, fmt.Errorf("cannot read file status %q", parts[i])
		}
		path := parts[i+1]
		files[path] = factory.ChangedFile{Path: path, Status: status}
	}
	for _, row := range strings.Split(stats, "\x00") {
		cols := strings.SplitN(row, "\t", 3)
		if len(cols) != 3 {
			continue
		}
		f := files[cols[2]]
		f.Added, _ = strconv.Atoi(cols[0])
		f.Removed, _ = strconv.Atoi(cols[1])
		files[f.Path] = f
	}
	untracked, err := git.Run(dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	// An untracked text file's lines, for its part of the patch: git diff against the base never shows a file
	// nobody added, though the list and the counts do.
	newText := map[string][]byte{}
	for _, path := range strings.Split(untracked, "\x00") {
		if path == "" {
			continue
		}
		f := factory.ChangedFile{Path: path, Status: "added"}
		full := filepath.Join(dir, path)
		info, err := os.Lstat(full)
		if err != nil {
			return nil, err
		}
		var content []byte
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(full)
			if err != nil {
				return nil, err
			}
			content = []byte(target)
		} else {
			content, err = os.ReadFile(full)
			if err != nil {
				return nil, err
			}
		}
		if len(content) > 0 && !bytes.ContainsRune(content, 0) {
			f.Added = bytes.Count(content, []byte{'\n'})
			if content[len(content)-1] != '\n' {
				f.Added++
			}
			if info.Mode().IsRegular() {
				newText[path] = content
			}
		}
		files[path] = f
	}
	// A COPY OF THE REPOSITORY LEFT IN THE CHECKOUT IS NOT THE CHANGE
	// (scratch.go): its files are not counted, judged or shown.
	var added []string
	for path, f := range files {
		if f.Status == "added" {
			added = append(added, path)
		}
	}
	copies := repoCopies(added, trackedAt(git, dir, base))
	for path := range files {
		if inCopy(path, copies) {
			delete(files, path)
		}
	}
	change := &factory.Change{Branch: strings.TrimSpace(branch)}
	if patch, e := git.Run(dir, append([]string{"diff", "--no-ext-diff", "--no-renames", "--no-color", base, "--"}, excludeCopies(copies)...)...); e == nil {
		patch += untrackedPatch(newText, copies)
		if len(patch) > 512000 {
			patch = patch[:512000]
			change.PatchTruncated = true
		}
		change.Patch = strings.ToValidUTF8(patch, "")
	}
	if len(files) > 0 {
		change.Stat = &factory.ChangeStat{Files: len(files)}
		for _, f := range files {
			change.Files = append(change.Files, f)
			change.Stat.Added += f.Added
			change.Stat.Removed += f.Removed
		}
		sort.Slice(change.Files, func(i, j int) bool { return change.Files[i].Path < change.Files[j].Path })
	}
	return change, nil
}

// recordChange runs on the holding machine after every completed round,
// including a failed check. A failed read retains the last readable snapshot.
func (lp *floorLoop) recordChange(c *loopCtl, job Job, res factory.StageResult) {
	git := ExecGit{}
	base := job.Item.ChangeBase
	current, curErr := lp.r.opts.Store.Get(c.id)
	if curErr == nil && current.ChangeBase != "" {
		// A rebase the factory carried out during the round moved the base
		// (rebase.go); the stored one is the pin from then on.
		base = current.ChangeBase
	}
	if factory.IsCIRepairStage(job.Stage) && curErr == nil {
		base = followChangeBase(git, job.Dir, current)
	}
	head, headErr := git.Run(job.Dir, "rev-parse", "HEAD")
	change, err := readChange(job.Dir, base)
	if err != nil {
		change = nil
	}
	_ = lp.write(c, func(it *factory.Item) error {
		if headErr == nil && head != "" {
			it.HeadCommit = strings.TrimSpace(head)
		}
		var tests []factory.StepTests
		if it.Change != nil {
			copy := *it.Change
			it.Change = &copy
			tests = append(tests, it.Change.Tests...)
		}
		if kindOf(job.Stage) == factory.StageCheck {
			// A later count-free run replaces earlier counts for this step.
			for i := 0; i < len(tests); i++ {
				if tests[i].Step == job.Stage.Name {
					tests = append(tests[:i], tests[i+1:]...)
					break
				}
			}
			if res.Tests != nil {
				tests = append(tests, factory.StepTests{Step: job.Stage.Name, TestCounts: *res.Tests})
			}
		}
		if change != nil {
			it.Change = change
		}
		if it.Change == nil && len(tests) > 0 {
			it.Change = &factory.Change{}
		}
		if it.Change != nil {
			it.Change.Tests = tests
		}
		return nil
	})
}

// validateChange keeps malformed machine reports out of the saved job.
func validateChange(change *factory.Change) error {
	stat := factory.ChangeStat{Files: len(change.Files)}
	seen := map[string]bool{}
	for _, f := range change.Files {
		if f.Path == "" || seen[f.Path] || f.Added < 0 || f.Removed < 0 {
			return fmt.Errorf("change files require unique paths and nonnegative counts")
		}
		seen[f.Path] = true
		switch f.Status {
		case "added", "modified", "removed":
		default:
			return fmt.Errorf("unknown change file status")
		}
		stat.Added += f.Added
		stat.Removed += f.Removed
	}
	if change.Stat != nil && *change.Stat != stat {
		return fmt.Errorf("change stat does not match files")
	}
	seen = map[string]bool{}
	for _, check := range change.Tests {
		if check.Step == "" || seen[check.Step] || check.Passed < 0 || check.Failed < 0 || check.Skipped < 0 || check.Passed+check.Failed+check.Skipped == 0 {
			return fmt.Errorf("change tests require unique steps and positive outcome counts")
		}
		seen[check.Step] = true
	}
	return nil
}

// changeGit keeps raw output because trimming can change a filename that
// starts with whitespace. Git is never allowed to prompt on this path.
type changeGit struct{}

func (changeGit) Run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", gitpolicy.WithoutAutoMaintenance(append([]string{"-C", dir}, args...)...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	raw, err := cmd.Output()
	return string(raw), err
}

// untrackedPatch writes each untracked text file as git writes a new file, in path order, leaving out a repository
// copy (scratch.go). A path git would quote (a tab, a newline, a quote) is left out rather than written unquoted.
func untrackedPatch(text map[string][]byte, copies []string) string {
	paths := make([]string, 0, len(text))
	for path := range text {
		if !inCopy(path, copies) && !strings.ContainsAny(path, "\t\n\"\\") {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, path := range paths {
		content := string(text[path])
		lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
		fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1", path, path, path)
		if len(lines) != 1 {
			fmt.Fprintf(&b, ",%d", len(lines))
		}
		b.WriteString(" @@\n")
		for _, line := range lines {
			b.WriteString("+" + line + "\n")
		}
		if !strings.HasSuffix(content, "\n") {
			b.WriteString("\\ No newline at end of file\n")
		}
	}
	return b.String()
}
