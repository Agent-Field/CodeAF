package session

// ── THE MERGE ROUND: ONE ATTEMPT AT A CONFLICT BEFORE IT IS A PERSON'S CALL ──
//
// A node whose work HOLDS and whose branch will not fasten is not a question
// about the work. Somebody changed the same lines on the person's branch while
// the node was working, and the two versions have to be brought together — which
// is ordinary work, of exactly the kind the node just did, and which the person
// was being handed because nothing here had ever tried it.
//
// So it is tried, once. The person's branch is merged INTO THE TASK'S BRANCH,
// inside the task's own working copy, where a conflict marker can be written
// without anybody's checkout being touched. A worker is put in front of the
// markers with the brief and both sides. The check runs again on what it left.
// The landing is retried. Only a round that fails reaches the card.
//
// ── THE THREE LAWS THIS FILE KEEPS ──
//
// NOTHING IS REWRITTEN IN PLACE. Before the merge, the task branch's tip is kept
// under a ref of its own ([beforeMergeRef]) — so whatever this round does, the
// branch the node actually produced is still nameable afterwards, by a person at
// their own terminal and by a second round.
//
// A CONFLICT MARKER NEVER REACHES THE PERSON'S CHECKOUT. Everything below runs
// in the node's worktree, on the node's branch; the person's tree is not read,
// not stashed and not merged into until the ordinary landing is retried
// (task_ledger.go's [landHome], groundcarry.go).
//
// AND A CONFLICT IS NEVER THE MODEL'S TO ACCEPT. The round is the ENGINE's, and
// what it produces is either a branch that merges — which lands the ordinary way,
// through the ordinary check — or a card with the files named. The one thing it
// may not do is decide on somebody's behalf that two versions of a file were
// really one.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// mergeRoundLimit is how many resolver rounds one node buys itself. ONE — the
// automatic one, spent at the landing. A person who reads the card and asks for
// another gets it through [Agent.ResolveConflict], which spends one more on
// demand; that is a decision somebody took, and it is not this bound.
const mergeRoundLimit = 1

// beforeMergeSuffix is what the ref holding the task branch's pre-merge tip is
// named with. It hangs off the branch's OWN name — `task/<slug>-<id>` becomes
// `task/<slug>-<id>-before-merge` — because that name is what every other
// sentence about this node's work already says, and a second naming scheme would
// be a ref a person could not connect to the branch on their card.
const beforeMergeSuffix = "-before-merge"

// beforeMergeRef is the ref this round keeps the branch's tip under.
func beforeMergeRef(branch string) string {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return ""
	}
	return branch + beforeMergeSuffix
}

// mergeRoundOutcome is what one round did, in the two facts anybody downstream
// needs: whether the branch will now fasten, and the files that stood in the way
// when it will not.
type mergeRoundOutcome struct {
	// resolved says the task branch now holds the person's branch merged into it
	// with no markers left, so the landing is worth retrying.
	resolved bool
	// files are the paths that conflicted, named for the card. They are read
	// while the conflicted index still holds them, which is the only moment they
	// exist ([conflictedPaths]).
	files []string
	// changed is the node's ledger with whatever the resolver wrote folded in.
	changed []string
	// tree is the working copy the round actually ran in, which is not always the
	// one it was handed: a copy the landing already unregistered is picked back up
	// on the way in, and that reading may correct the branch's own name
	// ([taskTree.reopenReleased]). Everything after the round — the check, the
	// retried landing, the undo — reads this one.
	tree taskTree
}

// mergeRoundFailedSentence is what a person reads under a conflict the round
// could not settle: that it was tried, and where the branch as the node left it
// can still be found.
//
// IT NAMES THE REF AND NOT THE FILES. The files are the ROW's, spelled once by
// the reading every surface draws from (task_status.go's [taskConflictReason]),
// and a report that listed them again would be the card arguing with itself
// about which copy is the answer. What only this round knows is that a round
// happened at all and that `<branch>-before-merge` exists — and a ref nobody was
// told about is a ref that looks like litter in six weeks.
func mergeRoundFailedSentence(branch string, files []string) string {
	if len(files) == 0 {
		return ""
	}
	return "a round was spent trying to bring the two versions together and could not; " +
		branch + " as this task left it is kept on " + beforeMergeRef(branch)
}

// mergeRoundAtLanding is the automatic round: it is asked at the moment a
// landing finds the branch would not fasten, and it answers the state the node
// lands in when it carried the work home.
//
// FALSE IS EVERY OTHER ROAD, and the caller lands the node exactly as it did
// before this existed. A round is not attempted at all where there is nothing to
// merge into — a folder ground, a mirror, a copy that is gone — and a round that
// ran and did not resolve is a card with the files named, which is the whole of
// what the design gives the person.
func (a *Agent) mergeRoundAtLanding(ctx context.Context, node *TaskNode, tree taskTree, changed []string, report string, log io.Writer) (TaskState, bool, string) {
	if !node.mergeRoundLeft() {
		return "", false, ""
	}
	outcome, ran := a.spendMergeRound(ctx, node, tree, changed, log)
	if !ran {
		return "", false, ""
	}
	tree = outcome.tree
	if !outcome.resolved {
		return "", false, mergeRoundFailedSentence(tree.branch, outcome.files)
	}
	// THE CHECK RUNS AGAIN ON THE RESULT. What is on the branch now is not what
	// anybody checked: a worker has just edited the very files the deliverable is
	// made of, and landing that on the strength of the check the round STARTED
	// from would be merging unread work under a verdict about something else.
	verdict := a.auditNode(ctx, node, tree, outcome.changed, "", log)
	if !verdict.verified {
		fmt.Fprintf(log, "merge round: the check did not pass what the round left — %s\n", verdict.report())
		a.undoMergeRound(node, tree, log)
		return "", false, mergeRoundFailedSentence(tree.branch, outcome.files)
	}
	// AND THE LANDING IS RETRIED, through the one road every landing takes
	// (task_ledger.go's [landHome]). It is retried HERE rather than by calling the
	// finishing line again, because the finishing line is what called this: one
	// round is one round, and a recursion through it would be a node that merged
	// its way round the bound.
	landed, merge, detail, _ := landHome(node, tree, outcome.changed, a.signsGitWork())
	if !cameHome(merge) {
		fmt.Fprintf(log, "merge round: it still would not land — %s\n", detail)
		return "", false, mergeRoundFailedSentence(tree.branch, outcome.files)
	}
	fmt.Fprintf(log, "merge round: resolved, and %s landed\n", tree.branch)
	node.finish(withReport(report, withReport(verdict.doneOutcome(), detail)), landed, tree.branch, merge)
	return TaskDone, true, ""
}

// spendMergeRound is the round itself, and it is the same body whether the
// engine spent it at a landing or a person asked for it on a card.
//
// It never returns an error. Every way this can go wrong is a round that did not
// resolve the conflict, which is a fact the caller already knows what to do
// with: the card, with the files named.
func (a *Agent) spendMergeRound(ctx context.Context, node *TaskNode, tree taskTree, changed []string, log io.Writer) (mergeRoundOutcome, bool) {
	tree, ok := resolvableTree(tree)
	if !ok {
		return mergeRoundOutcome{tree: tree}, false
	}
	home := currentBranch(tree.root)
	if home == "" || strings.EqualFold(home, tree.branch) {
		// A detached ground has no branch to merge, and a ground somehow standing
		// on the task's own branch has nothing to bring together.
		return mergeRoundOutcome{tree: tree}, false
	}
	// THE SURFACE HEARS THE NODE STILL FINISHING. Nothing has landed and nothing
	// was undone; a round spent bringing two versions of a file together is the
	// end of a run exactly as a repair round is (task_beat.go).
	defer a.enterPhase(node, taskBeatRepairing, 0, 0, mergeRoundGap)()
	node.mending(mergeRoundGap)
	defer node.mending("")

	// THE TIP IS KEPT BEFORE ANYTHING MOVES. Everything after this line is
	// reversible by naming this ref, which is what "nothing is rewritten in
	// place" means when the thing being rewritten is a branch.
	kept := beforeMergeRef(tree.branch)
	if err := keepBeforeMerge(tree, kept); err != nil {
		fmt.Fprintf(log, "merge round: %s could not be kept, so nothing was merged — %v\n", kept, err)
		return mergeRoundOutcome{tree: tree}, false
	}
	node.spendMergeRoundCount()

	out, err := privateGit(tree.dir, append(codeafGitIdentity(), "merge", "--no-edit", home)...)
	if err == nil {
		// The two branches had nothing to argue about after all — a merge git
		// could do by itself, which is the cheapest possible round.
		fmt.Fprintf(log, "merge round: %s merged into %s with nothing to resolve\n", home, tree.branch)
		return mergeRoundOutcome{resolved: true, changed: changed, tree: tree}, true
	}
	files := conflictedPaths(tree.dir)
	if len(files) == 0 {
		// A merge git refused before it touched the index leaves no conflicted
		// index and nothing a worker could resolve ([overwrittenPaths] says what
		// that shape is). It is not this round's to fix.
		fmt.Fprintf(log, "merge round: %s would not open on %s — %s\n", home, tree.branch, firstLine(out))
		abandonMerge(tree.dir)
		return mergeRoundOutcome{tree: tree}, false
	}
	fmt.Fprintf(log, "merge round: %s conflicts with %s in %s — one round to resolve it\n",
		tree.branch, home, namedFew(files, conflictNamesShown))

	wrote := a.runResolver(ctx, node, tree, home, files, changed, log)
	if problem := settleResolvedMerge(tree, files); problem != "" {
		fmt.Fprintf(log, "merge round: %s\n", problem)
		abandonMerge(tree.dir)
		return mergeRoundOutcome{files: files, changed: mergePaths(changed, wrote), tree: tree}, true
	}
	return mergeRoundOutcome{resolved: true, files: files, changed: mergePaths(changed, wrote), tree: tree}, true
}

// mergeRoundGap is what a person watching the card reads while the round runs.
// It is the plain sentence the row already carries for work that is finishing,
// and it names no machinery.
const mergeRoundGap = "bringing the two versions together"

// resolvableTree answers whether there is anything here a merge round could
// happen in, and picks a released working copy back up where there is.
//
// A folder ground, a mirror and a node that ran in the person's own tree all
// answer no: there is no branch, so there was never a merge to fail. A copy the
// landing already unregistered is reopened the way every other road that arrives
// after a settle reopens one ([taskTree.reopenReleased]).
func resolvableTree(tree taskTree) (taskTree, bool) {
	if tree.merge == mergeInPlace || tree.mode == TaskModeMirror {
		return tree, false
	}
	if strings.TrimSpace(tree.root) == "" || strings.TrimSpace(tree.branch) == "" || strings.TrimSpace(tree.dir) == "" {
		return tree, false
	}
	switch reopened, back, problem := tree.reopenReleased(); {
	case back:
		tree = reopened
	case problem != "":
		return tree, false
	}
	if info, err := os.Stat(tree.dir); err != nil || !info.IsDir() {
		return tree, false
	}
	if root, ok := repositoryRoot(tree.dir); !ok || root != canonicalPath(tree.dir) {
		return tree, false
	}
	return tree, true
}

// keepBeforeMerge writes the ref that makes this round reversible. It is a
// branch rather than a tag because a person recovering from it wants to check it
// out, and it is forced because a second round on the same node must keep the
// tip it is about to move rather than the one the first round moved.
//
// IT TAKES THE GROUND'S LOCK, briefly. A ref lives in the repository every
// worktree of it shares, so writing one races a sibling landing exactly as a
// merge does (task_lock.go).
func keepBeforeMerge(tree taskTree, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("the branch has no name to keep")
	}
	defer lockGitRoot(tree.place, tree.root)()
	out, err := git(tree.root, "branch", "-f", ref, tree.branch)
	if err != nil {
		return fmt.Errorf("%s", firstLine(out))
	}
	return nil
}

// settleResolvedMerge closes the merge the round opened, and answers the one
// sentence saying why it could not be closed.
//
// THE MARKERS ARE READ FROM THE FILES AND NOT FROM THE MODEL. A worker that says
// it resolved everything and left `<<<<<<<` in a file has produced a branch that
// compiles to nothing, and taking its word for it is exactly how a landing comes
// to carry a patch that is an unresolved merge (task_run.go's
// [Agent.landConflicted] was written from one).
func settleResolvedMerge(tree taskTree, files []string) string {
	if left := markedFiles(tree.dir, files); len(left) > 0 {
		return "conflict markers are still in " + namedFew(left, conflictNamesShown)
	}
	if out, err := git(tree.dir, append([]string{"add", "--"}, files...)...); err != nil {
		return "the resolved files could not be staged — " + firstLine(out)
	}
	if still := conflictedPaths(tree.dir); len(still) > 0 {
		return "git still holds " + namedFew(still, conflictNamesShown) + " as unresolved"
	}
	if out, err := privateGit(tree.dir, append(codeafGitIdentity(), "commit", "--no-edit")...); err != nil {
		return "the merge could not be committed — " + firstLine(out)
	}
	return ""
}

// markedFiles are the paths that still hold a conflict marker. Both fences are
// asked for, and with the trailing space git writes, because a line of seven
// angle brackets is a thing a person's own file may legitimately contain and a
// marker is not.
func markedFiles(dir string, files []string) []string {
	var left []string
	for _, name := range files {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			// A file the resolver DELETED is a resolution: one side of the merge
			// won outright. There is nothing left in it to hold a marker.
			continue
		}
		text := string(body)
		if strings.Contains(text, "<<<<<<< ") || strings.Contains(text, ">>>>>>> ") {
			left = append(left, name)
		}
	}
	return left
}

// undoMergeRound puts the branch back on the tip the round kept, for the one
// road where the round succeeded at git and failed at the work: the markers came
// out, the merge committed, and the check then found the result does not hold.
//
// The ref stays where it is. It is the record of what the node produced, and a
// person reading the card is owed it whether or not this round put the branch
// back onto it.
func (a *Agent) undoMergeRound(node *TaskNode, tree taskTree, log io.Writer) {
	ref := beforeMergeRef(tree.branch)
	if strings.TrimSpace(ref) == "" {
		return
	}
	var note string
	if out, err := git(tree.dir, "reset", "--hard", ref); err != nil {
		note = fmt.Sprintf("Rollback failed: %s could not be restored to %s — %v: %s. Inspect the current files; restoration was not confirmed.", tree.branch, ref, err, firstLine(out))
	} else {
		note = fmt.Sprintf("Rollback completed: %s was restored to %s after the check rejected the resolution. The resolver's conclusion and receipts below describe the abandoned attempt, not changes retained in the current files.", tree.branch, ref)
	}
	fmt.Fprintf(log, "merge round: %s\n", note)
	// The rollback happens after the resolver's answer was kept. Put this fact
	// first so a bounded later check cannot mistake that answer for current work.
	node.keepResultNoting(withReport(note, checkerConclusion(node, "")), log)
}

// ── the resolver ────────────────────────────────────────────────────────────

// runResolver puts a worker in front of the markers and answers what it wrote.
//
// IT IS THE REPAIR ROUND'S SHAPE (task_audit.go's [Agent.repairNode]): a fresh
// worker in the node's own working copy, on the node's own model, spoken to
// once, its spend folded onto the node. What differs is the instruction and only
// the instruction — this one is not being told what is missing from the work, it
// is being told that two people wrote the same lines.
func (a *Agent) runResolver(ctx context.Context, node *TaskNode, tree taskTree, home string, files, changed []string, log io.Writer) []string {
	child, err := a.newTaskAgentOn(ctx, tree.dir, node, "-resolve", "", false)
	if err != nil {
		fmt.Fprintf(log, "merge round: could not start a worker — %v\n", err)
		return nil
	}
	defer func() {
		_ = child.Close()
		a.foldTaskUsage(node, child)
	}()
	// The room follows the work, exactly as it does for a repair round: somebody
	// watching this node came to watch the node, and this is the node still
	// finishing (task_room.go).
	room := node.openRoom()
	spoke := room.speaker()
	room.speaking(child)
	defer room.speaking(spoke)

	wrote, stopped, runErr := runTaskChild(ctx, child, node, resolveInstruction(node, tree, home, files, changed), tree.dir, a.taskLimits(node), room, log)
	a.inheritGoogleData(child)
	// The recheck reads this resolver's conclusion and evidence, not the report
	// written before the files were merged and changed again.
	node.keepWorkerConclusion(lastSaid(child), log)
	node.keepReceipts(lastToolReceipts(child, auditReceiptCount))
	node.keepTestReceipts(lastTestReceipts(child))
	switch {
	case stopped != "":
		fmt.Fprintf(log, "merge round: %s\n", stopped)
	case runErr != nil:
		fmt.Fprintf(log, "merge round: the worker ended with an error — %v\n", runErr)
	}
	return wrote
}

// resolveInstruction is what the resolving worker is asked.
//
// THE BRIEF LEADS, because the question "which of these two versions is right"
// is unanswerable without knowing what the work is FOR — and the node's own
// assembled brief, bound to this working copy, is the only place that is written
// down ([TaskNode.instructionOn]).
//
// THE MERGE IS ALREADY OPEN AND THE WORKER MAY NOT TOUCH IT. A task worker's git
// may read anything and move nothing (taskgit.go), so a worker that reached for
// `git merge` or `git commit` would be refused mid-round and spend the rest of
// its turn arguing with a guard. The instruction says so plainly, in the same
// breath as what it IS being asked to do, because a rule stated without the
// alternative is a rule a model routes around.
func resolveInstruction(node *TaskNode, tree taskTree, home string, files, changed []string) string {
	var out strings.Builder
	out.WriteString(node.instructionOn(tree))
	if ground := repairGround(tree, changed); ground != "" {
		out.WriteString("\n\n" + repairSawHeading + "\n" + ground)
	}
	out.WriteString("\n\n" + resolveHeading + "\n")
	fmt.Fprintf(&out, "Your branch %s and %s both changed the same lines. %s has been merged into "+
		"this working copy and git could not settle these files:\n", tree.branch, home, home)
	for _, name := range files {
		out.WriteString(name + "\n")
	}
	out.WriteString("\n" + resolveRule)
	return out.String()
}

const (
	// resolveHeading opens the one section of the document that is about THIS
	// round, in the same register the repair round's finding heading uses.
	resolveHeading = "## The two versions to bring together"
	// resolveRule is what the worker may and may not do, said once. The verbs it
	// is refused are named so it does not spend a turn discovering them.
	resolveRule = "Open each of those files and write the version that keeps BOTH changes: the work " +
		"this task was asked for, and whatever the other side changed for its own reasons. Remove every " +
		"`<<<<<<<`, `=======` and `>>>>>>>` line as you go — a file left holding one is a file that " +
		"compiles to nothing. Where the two changes genuinely cannot both stand, keep the one the brief " +
		"above asks for and say in your reply which the other was.\n\n" +
		"Do not run `git merge`, `git commit`, `git add`, `git rebase`, `git checkout` or `git reset`: " +
		"the merge is already open and it is closed for you when you are done. Edit the files and " +
		"nothing else."
)

// ── the counters, and the door a person reaches ─────────────────────────────

// mergeRoundLeft reports whether this node still has its automatic round.
func (n *TaskNode) mergeRoundLeft() bool {
	if n == nil || n.graph == nil {
		return false
	}
	n.graph.mu.Lock()
	defer n.graph.mu.Unlock()
	return n.mergeRounds < mergeRoundLimit && !n.resolving
}

// spendMergeRoundCount records that a round has been bought, at the line that
// buys it — the ref is written, the branch is about to move, and a counter that
// rose before that would hold a node against a round nothing spent.
func (n *TaskNode) spendMergeRoundCount() {
	if n == nil || n.graph == nil {
		return
	}
	n.graph.mu.Lock()
	n.mergeRounds++
	n.graph.mu.Unlock()
}

// claimResolving takes the one round a node may have in flight, and answers
// false when one already is. It is the second half of the refusal
// [Agent.ResolveConflict] owes a surface: a person pressing the key twice must
// read one plain line rather than start a second worker in the same working copy
// as the first.
//
// AND THE CLAIM IS WRITTEN DOWN, which is what lets a resume say the round was
// cut rather than say nothing at all ([taskRecord.Resolving]). The checkpoint is
// taken with the lock let go of, because [TaskGraph.checkpoint] takes it itself.
func (n *TaskNode) claimResolving() (uint64, bool) {
	if n == nil || n.graph == nil {
		return 0, false
	}
	n.graph.mu.Lock()
	if n.resolving || n.settling != "" {
		// THE SETTLE'S CLAIM IS THIS DOOR'S TOO. A round and a settle are both
		// work in the node's own working copy
		// ([TaskNode.claimSettle]), so a round may not start over an
		// accept, refute or re-audit in flight — the same refusal the
		// settle's own door gives the round.
		n.graph.mu.Unlock()
		return 0, false
	}
	n.resolving = true
	n.resolvingGen++
	gen := n.resolvingGen
	n.graph.mu.Unlock()
	n.graph.checkpoint()
	return gen, true
}

func (n *TaskNode) releaseResolving(gen uint64) {
	if n == nil || n.graph == nil {
		return
	}
	// ONLY ITS OWN ROUND, by the same identity the settle's release keeps
	// ([TaskNode.releaseSettle]): a round that released early and emitted
	// (the failed-check road, the refused landing) re-raises the card, and a
	// second round pressed on that card owns the flag now — the first round's
	// deferred release must not hand the second one's guard back.
	n.graph.mu.Lock()
	if n.resolvingGen == gen {
		n.resolving = false
	}
	n.graph.mu.Unlock()
	n.graph.checkpoint()
}

// ResolveConflict spends ONE MORE merge round on a node whose branch would not
// fasten, on the person's word — the `[a] resolve it` of the card.
//
// AND ON A NODE WHOSE GROUND MOVED, which reaches the same card by the other
// road (task_run.go's [Agent.landShifted]). The round is exactly the right verb
// there and it needs nothing added: the person's branch is merged into the
// task's branch — often with nothing at all to resolve, since the branch would
// have fastened — the check runs again over the two changes together, and the
// landing is retried. Nothing here asks whether a marker was ever written, so
// the shift road was never refused; what it lacked was a card that offered it.
//
// IT RETURNS BEFORE THE ROUND DOES, for [Agent.reauditTask]'s reason: a round
// buys a model call, and a keypress that blocked on one would be a wedged
// surface. The node stays exactly where it is — needing a look — until the round
// lands, and when it does the person and the model hear about it on the same
// lane every other landing rides.
//
// IT REFUSES IN ONE LINE, which is the whole of what a surface can draw. There
// are two refusals and they are different facts: a node with no working copy left
// has nothing to resolve IN, and a node whose round is already running must not
// be given a second worker in the same directory as the first.
func (a *Agent) ResolveConflict(id uint64) error {
	a.settingsWrites.Add(1)
	defer a.settingsWrites.Add(-1)
	if err := a.CheckSettingsWork(); err != nil {
		return err
	}
	node := a.taskNode(id)
	if node == nil {
		if _, found, err := a.resolveCompletedRun(context.Background(), id, TaskAccept, "", TaskAskOwnerPerson); found {
			return err
		}
		return fmt.Errorf("no task %d in this session", id)
	}
	// THE ROUND IN FLIGHT IS ASKED ABOUT FIRST, and it is not tidiness: the
	// question "is somebody already editing that working copy" has to be answered
	// before anybody goes looking at the working copy, or two rounds race through
	// the look and both start.
	round, claimed := node.claimResolving()
	if !claimed {
		return fmt.Errorf("task %d is already being resolved — wait for that round to land", id)
	}
	tree, err := node.workingCopy(a.familyPlace(node), a.config.Workspace)
	if err != nil {
		node.releaseResolving(round)
		return err
	}
	if _, ok := resolvableTree(tree); !ok {
		node.releaseResolving(round)
		return fmt.Errorf("task %d has no working copy to resolve in — its work is on %s, and merging it is yours to do",
			id, strings.TrimSpace(tree.branch))
	}
	ctx, cancel := context.WithCancel(a.rootContext())
	// NO JOB ROW, NO ROUND. The registry is where the cancel is registered, so a
	// goroutine started without one would run on a bare context: no `jobs kill`,
	// no death at [Agent.Close], and a worker still editing a working copy in a
	// session that has gone (task_audit.go's [Agent.reauditTask] states the whole
	// argument).
	listed, err := a.jobs.startTask(node.id, "resolve · "+node.title(), cancel)
	if err != nil {
		cancel()
		node.releaseResolving(round)
		return fmt.Errorf("the merge round could not be started: %w — accept it or drop it instead", err)
	}
	report, changed, _, _ := node.leavings()
	go func() {
		defer cancel()
		defer node.releaseResolving(round)
		defer listed.settle(0)
		a.landResolved(ctx, node, tree, changed, report, taskLog(listed), round)
	}()
	return nil
}

// carryOnTheirWord is the tree this node's branch lands into WITH THE PERSON'S
// OWN WORD ON IT: their untracked copies of the files the task wrote may be
// moved aside for the merge and put back afterwards.
//
// IT IS SET AT EXACTLY ONE DOOR and nowhere else. The mark travels on the tree
// rather than on the node because the thing being authorised is a merge, and the
// merge is what holds the tree (groundcarry.go's [taskTree.carryUntrackedGround]
// states what it then does with them, and states that it never deletes one).
func carryOnTheirWord(tree taskTree) taskTree {
	tree.carry = true
	return tree
}

// landResolved is what an on-demand round does with what it produced, and it is
// the landing road rather than the run's: this node has already settled once, so
// what a resolved branch reaches is a RESETTLE, exactly as an accept and a late
// verdict do (task_audit.go's [Agent.landAudit]).
//
// A round that did not resolve leaves the node precisely as it was. There is
// nothing new to say — the card already names the files — and a second card
// saying the same thing in the same words is the noise the design's one-question
// law exists against.
func (a *Agent) landResolved(ctx context.Context, node *TaskNode, tree taskTree, changed []string, report string, log io.Writer, round uint64) {
	// THE PERSON'S OWN UNTRACKED COPIES ARE NOT A MERGE ROUND'S PROBLEM, and a
	// round spent on them is a worker and a model call spent on nothing: the round
	// merges the person's BRANCH into the task's, and a file git is not watching
	// is on no branch at all. So this road goes straight to the carry, on the word
	// the person just gave by pressing it (groundcarry.go).
	if node.groundHeldNow() {
		a.landCarried(node, tree, changed, report, log, round)
		return
	}
	outcome, ran := a.spendMergeRound(ctx, node, tree, changed, log)
	if !ran || !outcome.resolved || ctx.Err() != nil {
		// THE ROUND THAT NEVER PRODUCED A VERDICT STILL OWES THE NODE ITS WORD
		// BACK (#1077): a resolver that would not run, a merge that would not
		// open, a round somebody killed — every notice during the flight was
		// held down by [TaskNotice.Settling], and the answer already closed the
		// card, so silence here is the question swallowed until some unrelated
		// node move. Release before the notice is built, the same bargain every
		// failed road below keeps.
		node.releaseResolving(round)
		a.emitTaskUpdate(node.notice())
		return
	}
	tree = outcome.tree
	verdict := a.auditNode(ctx, node, tree, outcome.changed, "", log)
	if ctx.Err() != nil {
		// THE KILLED AUDIT OF A ROUND IS THE SAME DEBT, paid the same way: the
		// node is still unverified, and the person's `resolve it` has just
		// spent a round with no word back unless this emits.
		node.releaseResolving(round)
		a.emitTaskUpdate(node.notice())
		return
	}
	if !verdict.verified {
		fmt.Fprintf(log, "merge round: the check did not pass what the round left — %s\n", verdict.report())
		a.undoMergeRound(node, tree, log)
		// AND THE QUESTION COMES BACK WITH THE FAILURE AS ITS FATE. The release
		// comes before the notice is built: a notice carrying the round's claim
		// would suppress the very raise this emit exists to make
		// (task_landing_question.go's [Agent.publishLandingQuestion]).
		node.releaseResolving(round)
		a.emitTaskUpdate(node.notice())
		return
	}
	landed, merge, detail, why := landHome(node, tree, outcome.changed, a.signsGitWork())
	if why == refusedByYourFiles {
		// AND A ROUND THAT DISCOVERS THE OTHER ROAD ON ITS WAY HOME TAKES IT. A
		// checkpoint written before this road had a name comes back with nothing
		// marked, so the round is what finds out — and the person has already said
		// `resolve it`, which is the one word this needs.
		fmt.Fprintf(log, "merge round: it is your own copies in the way, not the branch\n")
		node.heldByYourFiles()
		a.landCarried(node, outcome.tree, outcome.changed, report, log, round)
		return
	}
	if !cameHome(merge) {
		fmt.Fprintf(log, "merge round: it still would not land — %s\n", detail)
		node.releaseResolving(round)
		a.emitTaskUpdate(node.notice())
		return
	}
	fmt.Fprintf(log, "merge round: resolved, and %s landed\n", tree.branch)
	node.checkSaid(auditGrade(verdict), 0)
	node.finish(withReport(report, withReport(verdict.doneOutcome(), detail)), landed, tree.branch, merge)
	node.graph.resettle(node, TaskDone)
}

// landCarried is `[a] resolve it` on the one road a merge round cannot help:
// the person's own untracked copies of the files the task wrote are sitting in
// the folder the branch lands into (groundcarry.go).
//
// IT SPENDS NO MODEL CALL AND ASKS NO CHECKER. There is nothing to resolve
// between two versions of a file when only one of them is on a branch: what the
// person answered is whether their own copies may be moved for the merge, and
// the answer was yes. So the landing is simply offered again with that word on
// the tree, and the node settles on what comes back.
//
// A CARRY THAT WOULD NOT GO LEAVES THE NODE EXACTLY WHERE IT WAS. Their tree is
// put back to the byte before this returns, the branch is still kept, and the
// card is still asking — which is the same bargain every other road out of
// [taskTree.comeHome] keeps.
func (a *Agent) landCarried(node *TaskNode, tree taskTree, changed []string, report string, log io.Writer, round uint64) {
	landed, merge, detail, _ := landHome(node, carryOnTheirWord(tree), changed, a.signsGitWork())
	if !cameHome(merge) {
		fmt.Fprintf(log, "resolve: your own copies could not be carried aside — %s\n", detail)
		node.finish(withReport(withYourCallLead(node.landingFacts(merge), detail), report), landed, tree.branch, merge)
		// RELEASED BEFORE THE NOTICE IS BUILT: the notice carries
		// [TaskNotice.Settling] now, and one built while the round's claim is
		// still held would suppress the very raise this emit exists to make.
		node.releaseResolving(round)
		a.emitTaskUpdate(node.notice())
		return
	}
	fmt.Fprintf(log, "resolve: %s landed, and your own copies were carried aside — %s\n", tree.branch, detail)
	// AND IT SETTLES AS THE PERSON'S OWN CALL, because that is what it was: the
	// check never answered on this node, nobody has read the work since, and the
	// only new fact is that the branch is now home. The receipt says who
	// (task_audit.go's [acceptedTookLine]).
	node.checkSaid(provider.ReadingVerifiedSuccess, 0)
	node.finish(withReport(acceptedLine("", TaskAskOwnerPerson), withReport(report, detail)), landed, tree.branch, merge)
	node.graph.resettle(node, TaskDone)
}
