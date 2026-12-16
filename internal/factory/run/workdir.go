package run

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/gitpolicy"
)

// ── WHERE AN ITEM'S WORK LIVES: A WORKTREE AND A BRANCH PER ITEM ───────────
//
// The hand run of the first item left its fix uncommitted on the person's
// own `main`, with no branch, and four benches shared that one checkout, so
// two items running at once would have written over each other. So an item
// never works in the person's checkout. It works in a git worktree of its
// own, `<store>/work/<repo>-<number>`, on a branch of its own,
// `<person>/<number>-<slug>` (factory by default), made from the checkout the first time a round
// needs a folder and reused by every round after.
//
// THE PERSON'S CHECKOUT IS NEVER TOUCHED. `git worktree add` writes only the
// new folder and the repository's shared refs; whatever is uncommitted in the
// checkout stays exactly where it was, and the item starts from a commit, not
// from that mess. THE WORKTREE AND THE BRANCH OUTLIVE THE RUN: a stop, a
// ship and a send back all keep them. Only a person's Drop deletes them
// ([Workdirs.Discard]), and only on this machine.

// Git runs one git command in dir and answers what it printed. The real one
// is [ExecGit]; a test may hand in its own.
type Git interface {
	Run(dir string, args ...string) (string, error)
}

// ExecGit is [Git] over the git binary on the PATH. NO SHELL: every argument
// reaches git as itself, so a branch or a folder name can never be read as a
// command. Git is told never to prompt, because nobody is at a keyboard to
// answer a password question, and a prompt would hold the round forever.
//
// Token, when it answers one, is the person's GitHub token, handed to git as
// an http header for github.com in the environment (never in the arguments,
// which any process on the machine can read): a push then goes as that
// person, whatever credential helper the machine has.
type ExecGit struct {
	Token func() string
	// Door, when set, is the organization's server runner's: a git bound to
	// a job ([JobGit]) reaches github.com only through that job's git door
	// on the organization server, which calls GitHub with the GitHub access
	// of the member who started the job. Token is then never used, and a git
	// bound to no job carries no credential at all.
	Door *GitDoor
	job  int
}

// GitDoor is where the server runner's jobs' git goes: the organization
// server's address and the runner's service access, sent as the Basic
// password to {Base}/v1/factory/git/{job}/….
type GitDoor struct {
	Base   string
	Access string
}

// JobDoorURL is the address that stands in for https://github.com/ for job's
// git: {base}/v1/factory/git/{job}/github.com/.
func JobDoorURL(base string, job int) string {
	return strings.TrimRight(base, "/") + api.FactoryGitPath + strconv.Itoa(job) + "/github.com/"
}

// ForJob is g bound to the job it works for.
func (g ExecGit) ForJob(it factory.Item) Git {
	g.job = it.ID
	return g
}

// gitFor is the runner's git bound to the job it works for.
func (r *Runner) gitFor(it factory.Item) Git {
	if r.opts.Git == nil {
		return ExecGit{}
	}
	return JobGit(r.opts.Git, it)
}

// JobGit is git bound to the job it works for, when it is a git that goes
// through a job's door; any other git is answered as it is.
func JobGit(git Git, it factory.Item) Git {
	if bound, ok := git.(interface{ ForJob(factory.Item) Git }); ok {
		return bound.ForJob(it)
	}
	return git
}

// Run runs `git -C dir args...`. A failure's error is gits last line.
func (g ExecGit) Run(dir string, args ...string) (string, error) {
	return g.RunContext(context.Background(), dir, args...)
}

// RunContext is [ExecGit.Run] ended when ctx is: a clone through a job's
// door keeps the clone's time limit, as a direct clone does.
func (g ExecGit) RunContext(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", gitpolicy.WithoutAutoMaintenance(append([]string{"-C", dir}, args...)...)...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(g.env(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if line := lastLine(text); line != "" {
			return text, errors.New(line)
		}
		return text, err
	}
	return text, nil
}

// env is the environment g's git runs in: the job's door route on the
// server runner, else the token's github.com header.
func (g ExecGit) env() []string {
	if g.Door == nil {
		return gitEnv(g.Token)
	}
	out := withoutGitConfig(os.Environ())
	if g.job <= 0 || strings.TrimSpace(g.Door.Base) == "" {
		return out
	}
	door := JobDoorURL(g.Door.Base, g.job)
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + g.Door.Access))
	return append(out,
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url."+door+".insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/",
		"GIT_CONFIG_KEY_1=http."+strings.TrimSuffix(door, "github.com/")+".extraheader",
		"GIT_CONFIG_VALUE_1=AUTHORIZATION: basic "+basic)
}

// withoutGitConfig is env without any GIT_CONFIG_COUNT/KEY_n/VALUE_n, which
// the door's or the token's settings would otherwise be counted among.
func withoutGitConfig(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name == "GIT_CONFIG_COUNT" || strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// gitEnv is the process environment, with token's github.com header when
// it answers one, in place of any GIT_CONFIG_COUNT/KEY_n/VALUE_n of its own,
// which the header would otherwise be counted among.
func gitEnv(token func() string) []string {
	tok := ""
	if token != nil {
		tok = strings.TrimSpace(token())
	}
	if tok == "" {
		return os.Environ()
	}
	out := withoutGitConfig(os.Environ())
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
	return append(out,
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.https://github.com/.extraheader",
		"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+basic)
}

// lastLine is the last line of s that says something.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// Workdirs makes and finds the items' worktrees under one root.
type Workdirs struct {
	root string
	git  Git
	// Prefix chooses the namespace for new branches. Existing worktrees and
	// recorded branches keep their names through reassignment and recovery.
	Prefix func(factory.Item) string
	// Log, when set, is told the line `branch: <name>` once, when an item's
	// worktree is made: that line is how the post stage's `pr` knows which
	// branch to push. The wire sets it to [StoreLog].
	Log func(it factory.Item, line string)

	// mu holds one `git worktree add` at a time. Two benches making their
	// worktrees from one checkout at the same moment would race on the
	// repository's own lock files, and one of them would fail for nothing.
	mu sync.Mutex
}

// NewWorkdirs makes the items' worktrees under root, which the wire sets to
// `<store dir>/work` (`~/.codeaf/v3/factory/work`).
func NewWorkdirs(root string, git Git) *Workdirs {
	if git == nil {
		git = ExecGit{}
	}
	return &Workdirs{root: root, git: git}
}

// Dir is where its worktree lives: `<root>/<repo-short>-<number>`.
func (w *Workdirs) Dir(it factory.Item) string {
	repo := strings.TrimSpace(it.Repo)
	repo = repo[strings.LastIndex(repo, "/")+1:]
	if repo == "" {
		repo = "item"
	}
	return filepath.Join(w.root, repo+"-"+itemDigits(it))
}

// Branch keeps the recorded branch, or chooses <prefix>/<number>-<slug> for
// new work: the job's stamped repository prefix ([factory.Item.BranchPrefix])
// when it has one, else Prefix's (the person's handle), else factory.
func (w *Workdirs) Branch(it factory.Item) string {
	if branch := recordedWorkBranch(it); branch != "" {
		return branch
	}
	branch := itemBranch(it)
	if prefix := strings.Trim(it.BranchPrefix, "/ "); prefix != "" {
		return prefix + "/" + strings.TrimPrefix(branch, "factory/")
	}
	if w.Prefix != nil {
		prefix := strings.Trim(w.Prefix(it), "/ ")
		if prefix != "" {
			return prefix + "/" + strings.TrimPrefix(branch, "factory/")
		}
	}
	return branch
}

// A log line cannot authorize deleting an unrelated branch. Only the shape
// made for this job is a worktree record, including an earlier person's prefix.
func recordedWorkBranch(it factory.Item) string {
	if it.Stream == nil {
		return ""
	}
	digits := itemDigits(it)
	for i := len(it.Stream.Log) - 1; i >= 0; i-- {
		branch, ok := strings.CutPrefix(it.Stream.Log[i].Text, "branch: ")
		if !ok {
			continue
		}
		prefix, tail, ok := strings.Cut(branch, "/")
		if !ok || prefix == "" || strings.IndexFunc(prefix, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') }) >= 0 {
			continue
		}
		if tail == digits || strings.HasPrefix(tail, digits+"-") {
			return branch
		}
	}
	return ""
}

// For answers its worktree, making it from checkout the first time. A
// worktree git already lists at that folder is used as it is, on whatever
// branch it has; a branch that exists without a worktree is checked out into
// a new one; otherwise the branch is made from the remote's default branch,
// fetched first ([FetchDefault]), and a fetch that fails refuses the folder.
func (w *Workdirs) For(it factory.Item, checkout string) (string, error) {
	checkout = strings.TrimSpace(checkout)
	if checkout == "" {
		return "", fmt.Errorf("codeaf does not know where %s is checked out", strings.TrimSpace(it.Repo))
	}
	dir := w.Dir(it)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.listed(checkout, dir) {
		// A FOLDER THAT LEFT ITS BRANCH IS PUT BACK OR REFUSED before a round
		// or the landing reads it (onbranch.go).
		if err := w.keepOnBranch(it, dir); err != nil {
			return "", err
		}
		// A new run can have a fresh stream but still reuse this worktree.
		// Restore its actual branch record before briefs or publishing use it.
		if w.Log != nil {
			if branch, err := w.git.Run(dir, "branch", "--show-current"); err == nil {
				branch = strings.TrimSpace(branch)
				if branch != "" && branch != branchFor(it) {
					w.Log(it, "branch: "+branch)
				}
			}
		}
		if isPull(it) {
			w.toHead(it, checkout, dir)
		}
		return dir, nil
	}
	fail := func(err error) (string, error) {
		return "", fmt.Errorf("could not make a worktree for %s: %s", it.Ref(), lastLine(err.Error()))
	}
	if err := os.MkdirAll(w.root, 0o700); err != nil {
		return fail(err)
	}
	// A worktree whose folder was deleted by hand still holds its branch in
	// gits books until it is pruned, and the add below would be refused.
	_, _ = w.git.Run(checkout, "worktree", "prune")
	branch := w.Branch(it)
	_, verr := w.git.Run(checkout, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	existing := verr == nil
	start := w.base(checkout)
	if isPull(it) {
		head, ok, err := w.fetchPull(it, checkout)
		if err != nil {
			return "", fmt.Errorf("could not fetch the head of %s: %s", it.Ref(), lastLine(err.Error()))
		}
		if ok {
			start = head
		}
	} else if !existing {
		// A NEW BRANCH STARTS AT THE REMOTE'S CURRENT DEFAULT HEAD, fetched
		// now: a checkout's own origin refs are only as new as its last
		// fetch, and a job cut from them misses what merged since (t-aa0u).
		ref, _, ok, err := FetchDefault(JobGit(w.git, it), checkout)
		if err != nil {
			return "", fmt.Errorf("could not fetch the default branch of %s, so %s was not started from an old copy of it: %s", strings.TrimSpace(it.Repo), it.Ref(), lastLine(err.Error()))
		}
		if ok {
			start = ref
		}
	}
	var err error
	if existing {
		_, err = w.git.Run(checkout, "worktree", "add", dir, branch)
	} else {
		_, err = w.git.Run(checkout, "worktree", "add", "--no-track", "-b", branch, dir, start)
	}
	if err != nil {
		return fail(err)
	}
	if w.Log != nil {
		w.Log(it, "branch: "+branch)
	}
	if existing && isPull(it) {
		w.toHead(it, checkout, dir)
	}
	return dir, nil
}

// ── A PULL REQUEST IS REVIEWED AT ITS OWN HEAD ─────────────────────────────
//
// THE STEP MUST NEVER NEED THE NETWORK OR GIT PLUMBING TO SEE WHAT IT IS
// REVIEWING. On the 2026-10-09 run of a pull request the read step's
// worktree was cut from the default branch, so the change it was asked to
// read was not in it; its `git remote` and `git worktree` were refused (an
// unattended run reads no other branch's books) and it fell back to fetching
// the pull request's diff page off the web. So a pull request's worktree is
// cut at the pull request's head: `refs/pull/<n>/head`, which the base
// repository serves for a fork's pull request too, kept at
// `refs/factory/pull/<n>`, with the base branch fetched beside it so
// `git diff origin/<base>...HEAD` is the change.

// isPull says whether it is a pull request with a number to fetch.
func isPull(it factory.Item) bool { return it.Kind == factory.KindPR && it.Num > 0 }

// pullRef is where a pull request's head is kept in the checkout's refs.
func pullRef(it factory.Item) string { return "refs/factory/pull/" + strconv.Itoa(it.Num) }

// PullBase is the ref a pull request's change is read against in its
// worktree: `origin/<base>` when the item knows its base branch, else
// `origin/HEAD`, the remote's default branch.
func PullBase(it factory.Item) string {
	if b := strings.TrimSpace(it.Base); b != "" {
		return "origin/" + b
	}
	return "origin/HEAD"
}

// fetchPull fetches the pull request's head into [pullRef], and its base
// branch beside it when the item names one, and answers the ref. ok is false
// with no error when the checkout has no `origin`, a repository made on this
// machine whose pull requests have nowhere to be fetched from: its worktree
// is then cut the way an issue's is.
func (w *Workdirs) fetchPull(it factory.Item, checkout string) (string, bool, error) {
	if _, err := w.git.Run(checkout, "remote", "get-url", "origin"); err != nil {
		return "", false, nil
	}
	ref := pullRef(it)
	specs := []string{"+refs/pull/" + strconv.Itoa(it.Num) + "/head:" + ref}
	if b := strings.TrimSpace(it.Base); b != "" && !strings.ContainsAny(b, " :~^?*[\\") {
		specs = append(specs, "+refs/heads/"+b+":refs/remotes/origin/"+b)
	}
	if _, err := JobGit(w.git, it).Run(checkout, append([]string{"fetch", "--no-tags", "--quiet", "origin"}, specs...)...); err != nil {
		return "", false, err
	}
	return ref, true, nil
}

// toHead brings a pull request's existing worktree to its head, when it has
// not been fetched yet or the head moved since, and when that loses nothing:
// the worktree has no commit of its own (every commit on it is on the head or
// on a remote branch) and nothing uncommitted. A worktree a step already wrote
// into stays where it is. It is best effort: a fetch that fails leaves the
// worktree as it was, and the round reads what is there.
func (w *Workdirs) toHead(it factory.Item, checkout, dir string) {
	ref := pullRef(it)
	have, err := w.git.Run(checkout, "rev-parse", "--verify", "--quiet", ref)
	have = strings.TrimSpace(have)
	if err == nil && (it.HeadSHA == "" || strings.EqualFold(have, it.HeadSHA)) {
		if at, herr := w.git.Run(dir, "rev-parse", "HEAD"); herr == nil && strings.TrimSpace(at) == have {
			return
		}
	} else {
		if _, ok, ferr := w.fetchPull(it, checkout); ferr != nil || !ok {
			return
		}
	}
	if own, err := w.git.Run(dir, "rev-list", "--count", "HEAD", "--not", ref, "--remotes=origin"); err != nil || strings.TrimSpace(own) != "0" {
		return
	}
	if dirty, err := w.git.Run(dir, "status", "--porcelain"); err != nil || strings.TrimSpace(dirty) != "" {
		return
	}
	if _, err := w.git.Run(dir, "reset", "--keep", ref); err != nil {
		return
	}
	if w.Log != nil {
		short, _ := w.git.Run(dir, "rev-parse", "--short", "HEAD")
		w.Log(it, "at the head of "+it.Ref()+": "+strings.TrimSpace(short))
	}
}

// listed says whether git already has a worktree at dir. Both sides go
// through EvalSymlinks, because git prints the resolved path and a temp
// folder is often reached through a link.
func (w *Workdirs) listed(checkout, dir string) bool {
	out, err := w.git.Run(checkout, "worktree", "list", "--porcelain")
	if err != nil {
		return false
	}
	want := samePath(dir)
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok && samePath(p) == want {
			return true
		}
	}
	return false
}

// heldIn is the worktree of checkout, inside this work root, that has branch
// checked out, or "". An earlier release named the job's folder differently
// (the repository's display name, not its slug), so the folder [Workdirs.Dir]
// names is not the only one a job's branch can be held in. Only a folder under
// the work root counts: a person's own worktree is never removed.
func (w *Workdirs) heldIn(checkout, branch string) string {
	out, err := w.git.Run(checkout, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	root, dir := samePath(w.root), ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			dir = p
		} else if line == "branch refs/heads/"+branch {
			if rel, err := filepath.Rel(root, samePath(dir)); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !strings.Contains(rel, string(filepath.Separator)) {
				return dir
			}
		}
	}
	return ""
}

func samePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// FetchDefault fetches the remote's default branch into dir's
// `refs/remotes/origin/<name>` and answers that ref and the name. The name is
// the remote's own (`git ls-remote --symref origin HEAD`), never assumed:
// only a remote that does not say falls back to the checkout's recorded
// origin/HEAD. ok is false with no error when dir has no `origin` (a
// repository made on this machine) or the remote names no default branch
// (an empty one), whose work starts from what it has. An
// error is a remote that could not be read or fetched, which the caller says
// rather than starting from a stale copy.
func FetchDefault(git Git, dir string) (ref, name string, ok bool, err error) {
	if _, err := git.Run(dir, "remote", "get-url", "origin"); err != nil {
		return "", "", false, nil
	}
	out, err := git.Run(dir, "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return "", "", true, err
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, found := strings.CutPrefix(strings.TrimSpace(line), "ref: refs/heads/"); found {
			name, _, _ = strings.Cut(rest, "\t")
			name = strings.TrimSpace(name)
			break
		}
	}
	if name == "" {
		if local, lerr := git.Run(dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); lerr == nil {
			name = strings.TrimPrefix(strings.TrimSpace(local), "origin/")
		}
	}
	if name == "" {
		// A remote with no default branch (a new, empty repository) has no
		// newer copy to miss: the work starts from what the checkout has.
		return "", "", false, nil
	}
	if strings.HasPrefix(name, "-") || strings.Contains(name, "..") || strings.ContainsAny(name, " :~^?*[\\") {
		return "", "", true, fmt.Errorf("the remote named %q as its default branch, which is not a branch name git can fetch", name)
	}
	ref = "refs/remotes/origin/" + name
	if _, err := git.Run(dir, "fetch", "--no-tags", "--quiet", "origin", "+refs/heads/"+name+":"+ref); err != nil {
		return "", "", true, err
	}
	return ref, name, true, nil
}

// base is the commit a new item branch starts from: the checkout's
// `origin/HEAD` target when git knows it (the remote's default branch, so the
// person's own unpushed commits never ride along into a pull request), else
// the branch the checkout is on, else its HEAD.
func (w *Workdirs) base(checkout string) string {
	if ref, err := w.git.Run(checkout, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		if ref = strings.TrimSpace(ref); ref != "" {
			return ref
		}
	}
	if cur, err := w.git.Run(checkout, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		if cur = strings.TrimSpace(cur); cur != "" {
			return cur
		}
	}
	return "HEAD"
}

// jobDir is the folder a round of it runs in: [Options.Workdir]'s when the
// runner has one, else [Options.RepoDir]'s. loop.go's job() calls it in place
// of reading RepoDir itself, and keeps the error on the Job for [runIn].
func (lp *floorLoop) jobDir(it factory.Item) (string, error) {
	if wd := lp.r.opts.Workdir; wd != nil {
		return wd(it)
	}
	if lp.r.opts.RepoDir != nil {
		return lp.r.opts.RepoDir(it.Repo), nil
	}
	return "", nil
}

// runIn runs one round of job, unless its folder could not be made: then the
// round fails with that sentence and the executor is never called, because a
// stage run anywhere else would be run in the person's checkout.
func runIn(ctx context.Context, exec Executor, job Job) (factory.StageResult, error) {
	if job.dirErr != nil {
		return factory.StageResult{}, job.dirErr
	}
	return exec.Run(ctx, job)
}

// ErrNoRemote is a push from a repository with no `origin`.
var ErrNoRemote = errors.New("no remote to push to")

// GitPush is the post stage's push over git: `git push -u origin <branch>`
// from dir, after checking there is an `origin` at all. NEVER A FORCE-PUSH:
// a remote branch that moved refuses the push, and [placeRejected] decides.
func GitPush(git Git) func(dir, branch string, before ...func() error) error {
	if git == nil {
		git = ExecGit{}
	}
	return func(dir, branch string, before ...func() error) error {
		if _, err := git.Run(dir, "remote", "get-url", "origin"); err != nil {
			return ErrNoRemote
		}
		for _, check := range before {
			if err := check(); err != nil {
				return err
			}
		}
		output, err := git.Run(dir, "push", "-u", "origin", branch)
		if err != nil && strings.TrimSpace(output) != "" {
			// Git's final hint can hide the rejection; keep the complete push
			// response so publishing classifies the failure before displaying it.
			return fmt.Errorf("%s: %w", strings.TrimSpace(output), err)
		}
		return err
	}
}

// StoreLog is [Workdirs.Log] over st: the line is appended to the item's
// stream the way the loop appends its own, through Annotate, so the line
// does not make the row read as just changed.
func StoreLog(st *store.Store, clock func() time.Time) func(it factory.Item, line string) {
	if clock == nil {
		clock = time.Now
	}
	return func(it factory.Item, line string) {
		if st == nil || it.ID <= 0 {
			return
		}
		_ = st.Annotate(it.ID, func(x *factory.Item) error {
			if x.Stream == nil {
				x.Stream = &factory.Stream{}
			}
			loopSay(x, clock(), "thought", line)
			return nil
		})
	}
}

// itemDigits is the item's number as a folder and a branch spell it: the
// digits of its ref, or for an item with no number (a CI run) its ref and its
// id, so two of those never share a worktree.
func itemDigits(it factory.Item) string {
	ref := it.KeyRef()
	if d, ok := strings.CutPrefix(ref, "#"); ok {
		return d
	}
	return fmt.Sprintf("%s-%d", ref, it.ID)
}

// itemBranch is `factory/<number>-<slug>`, the slug the title lowercased
// with every run of other characters one dash, at most forty characters.
func itemBranch(it factory.Item) string {
	var slug []rune
	dash := false
	for _, r := range strings.ToLower(it.Title) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			slug = append(slug, r)
			dash = false
		} else if !dash && len(slug) > 0 {
			slug = append(slug, '-')
			dash = true
		}
		if len(slug) >= 40 {
			break
		}
	}
	s := strings.Trim(string(slug), "-")
	if s == "" {
		return "factory/" + itemDigits(it)
	}
	return "factory/" + itemDigits(it) + "-" + s
}

// ── WHAT A DROP THROWS AWAY ─────────────────────────────────────────────────
//
// A DROP DELETES THE JOB'S LOCAL WORK AND NOTHING ELSE: its worktree folder,
// exactly [Workdirs.Dir], and its local branch, exactly the one the runner made
// for it. Nothing is found by a pattern, the person's checkout is never touched,
// and nothing on GitHub is: a branch already pushed and a pull request already
// opened stay where they are. A PULL REQUEST'S JOB KEEPS ITS BRANCH. Its
// worktree is the pull request's head, someone else's work, so only the folder
// goes. Before anything is deleted, [Workdirs.Work] says what would be lost, so
// a drop can ask the person first.

// Work is what a job's local branch and folder hold that deleting them loses.
type Work struct {
	// Commits is how many commits the job's branch has beyond the commit it
	// started from. A pull request's job counts none: its branch is kept.
	Commits int
	// Uncommitted says the folder holds changes not committed, untracked
	// files among them (ignored files are not work).
	Uncommitted bool
}

// Any says whether there is anything to lose.
func (w Work) Any() bool { return w.Commits > 0 || w.Uncommitted }

// String names the work plainly: `3 commits and uncommitted changes`,
// `1 commit`, `uncommitted changes`, or "" for none.
func (w Work) String() string {
	var parts []string
	switch {
	case w.Commits == 1:
		parts = append(parts, "1 commit")
	case w.Commits > 1:
		parts = append(parts, strconv.Itoa(w.Commits)+" commits")
	}
	if w.Uncommitted {
		parts = append(parts, "uncommitted changes")
	}
	return strings.Join(parts, " and ")
}

// Work reads what the job's worktree and branch hold. A job with neither on
// this machine holds nothing. An error means the work could not be read, which
// a drop must treat as work it cannot see, never as none.
func (w *Workdirs) Work(it factory.Item, checkout string) (Work, error) {
	var out Work
	repo, dir := w.repoOf(it, checkout), w.Dir(it)
	if repo == "" {
		return out, nil
	}
	if w.listed(repo, dir) {
		status, err := w.git.Run(dir, "status", "--porcelain")
		if err != nil {
			return Work{}, fmt.Errorf("could not read the folder of %s: %s", it.Ref(), lastLine(err.Error()))
		}
		out.Uncommitted = strings.TrimSpace(status) != ""
	}
	if it.Kind == factory.KindPR {
		return out, nil
	}
	ref := "refs/heads/" + w.ownBranch(it)
	if _, err := w.git.Run(repo, "rev-parse", "--verify", "--quiet", ref); err != nil {
		return out, nil
	}
	// The run pinned the commit it started from (ChangeBase); a branch made
	// before that pin, or on a machine that never fetched it, is counted from
	// the commit a new branch would start from instead.
	count := func(base string) (int, error) {
		n, err := w.git.Run(repo, "rev-list", "--count", ref, "--not", base)
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(strings.TrimSpace(n))
	}
	var n int
	var err error
	if pinned := strings.TrimSpace(it.ChangeBase); pinned == "" {
		n, err = count(w.base(repo))
	} else if n, err = count(pinned); err != nil {
		n, err = count(w.base(repo))
	}
	if err != nil {
		return Work{}, fmt.Errorf("could not read the branch of %s: %s", it.Ref(), lastLine(err.Error()))
	}
	out.Commits = n
	return out, nil
}

// Discard deletes the job's worktree (`git worktree remove --force`) and,
// unless it works on a pull request, its local branch (`git branch -D`), in
// the repository that worktree belongs to. What is already gone is not an
// error, so a second discard does nothing.
func (w *Workdirs) Discard(it factory.Item, checkout string) error {
	repo, dir := w.repoOf(it, checkout), w.Dir(it)
	if repo == "" {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.listed(repo, dir) {
		if _, err := w.git.Run(repo, "worktree", "remove", "--force", dir); err != nil {
			return fmt.Errorf("could not delete the folder of %s: %s", it.Ref(), lastLine(err.Error()))
		}
	}
	// The scratch folder beside it goes with it (scratch.go).
	if scratch := ScratchDir(dir); scratch != "" {
		_ = os.RemoveAll(scratch)
	}
	if it.Kind == factory.KindPR {
		return nil
	}
	branch := w.ownBranch(it)
	if _, err := w.git.Run(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	if held := w.heldIn(repo, branch); held != "" {
		if _, err := w.git.Run(repo, "worktree", "remove", "--force", held); err != nil {
			return fmt.Errorf("could not delete the folder of %s: %s", it.Ref(), lastLine(err.Error()))
		}
	}
	if _, err := w.git.Run(repo, "branch", "-D", branch); err != nil {
		return fmt.Errorf("could not delete the branch of %s: %s", it.Ref(), lastLine(err.Error()))
	}
	return nil
}

// repoOf is the repository the job's worktree belongs to. When the folder is a
// worktree, git names its repository from inside it, so a worktree made from
// another checkout of the same repository (the folder a window was opened in)
// is still found; the answer counts only when that repository lists this exact
// folder as its worktree, so a stray folder inside some other repository is
// never mistaken for one. Otherwise it is checkout, the factory's own.
func (w *Workdirs) repoOf(it factory.Item, checkout string) string {
	dir := w.Dir(it)
	if out, err := w.git.Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		if common := strings.TrimSpace(out); common != "" && w.listed(common, dir) {
			return common
		}
	}
	return strings.TrimSpace(checkout)
}

// ownBranch is the branch the runner actually made, which the job's change
// names, rather than one spelled from a title renamed since.
func (w *Workdirs) ownBranch(it factory.Item) string {
	if branch := recordedWorkBranch(it); branch != "" {
		return branch
	}
	if it.Change != nil && strings.HasPrefix(it.Change.Branch, "factory/"+itemDigits(it)+"-") {
		return it.Change.Branch
	}
	return w.Branch(it)
}
