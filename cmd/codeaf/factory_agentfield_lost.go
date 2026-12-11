package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// afLostAfter allows a long, quiet model call: one coder call of a large
// build can run well past half an hour without a new line in its tree. It is
// the last resort for an execution nothing else reports lost (AgentField marks
// one its node's restart orphaned itself). A pending approval has no
// inactivity deadline; its person may take as long as they need.
const afLostAfter = 2 * time.Hour

// afLostAfterWords says afLostAfter as a person reads it.
const afLostAfterWords = "2 hours"

func afLostSubject(run factory.AgentFieldRun) string {
	if strings.HasPrefix(run.Target, "swe-planner.") {
		return "The SWE-AF build"
	}
	return "The AgentField run"
}

// lostRun distinguishes an authoritative missing execution from a connection
// error. Repeated readings and successful HTTP requests are not progress.
func (r *afRemote) lostRun(ctx context.Context, client afClient, run factory.AgentFieldRun, tree agentfield.TreeNode, treeErr error) string {
	if ctx.Err() != nil {
		return ""
	}
	subject := afLostSubject(run)
	if treeErr == nil {
		if tree.Status == "unknown" || tree.Status == "not_found" {
			return subject + " was lost. AgentField no longer knows its execution."
		}
		if tree.StatusReason != nil && strings.Contains(*tree.StatusReason, "agent_restart_orphaned") {
			return subject + " was lost when its node restarted."
		}
	}
	if status, ok := client.(interface {
		ExecutionStatus(context.Context, string) (string, error)
	}); ok {
		state, err := status.ExecutionStatus(ctx, run.ExecutionID)
		var refused *agentfield.Error
		if errors.As(err, &refused) && (refused.Code == http.StatusNotFound || refused.Code == http.StatusGone) {
			return subject + " was lost. AgentField no longer knows its execution."
		}
		// A PERSON'S REJECT IS NOT A LOSS. The control plane may say cancelled
		// before the tree shows the end; the Reject's own path ends the job
		// Rejected with the person's words once the tree catches up.
		if err == nil && !afRejectedRun(run, tree) {
			switch strings.ToLower(strings.TrimSpace(state)) {
			case "unknown", "not_found":
				return subject + " was lost. AgentField no longer knows its execution."
			case "failed", "error":
				if !afEnded(tree.Status) {
					return subject + " failed on AgentField."
				}
			case "cancelled", "canceled":
				if !afEnded(tree.Status) {
					return subject + " was cancelled on AgentField."
				}
			case "timeout", "timed_out":
				if !afEnded(tree.Status) {
					return subject + " timed out on AgentField."
				}
			}
		}
	}
	// An unreadable tree is no evidence of loss: a control plane that cannot
	// be reached for a while must not end every build it holds.
	if treeErr != nil || afEnded(tree.Status) {
		return ""
	}
	// A NODE'S CURRENT INSTANCE IS NOT THIS BUILD'S FATE. A node may run several
	// instances, and a redeploy drains the old one; the control plane reads the
	// instance that ran the execution and marks it agent_restart_orphaned (read
	// above) when that instance is gone. Comparing the node's one reported
	// instance here ended healthy builds.
	// A live approval is deliberate silence. Missing executions and node
	// restarts above still end it, so an orphaned approval cannot pin a slot.
	if run.Waiting != nil || tree.Status == "waiting" {
		return ""
	}
	at := run.ProgressAt
	if !at.IsZero() && r.clock().Sub(at) >= afLostAfter {
		// Read new activity before declaring silence: the tree or relay may have
		// changed since the last saved reading.
		if run.ProgressKey != "" && run.ProgressKey != r.progressKey(tree) {
			return ""
		}
		if notes, ok := client.(interface {
			Notes(context.Context, string) ([]agentfield.Note, error)
		}); ok {
			if said, err := notes.Notes(ctx, run.ExecutionID); err == nil {
				for _, note := range said {
					if !note.Timestamp.IsZero() && r.clock().Sub(note.Timestamp) < afLostAfter {
						return ""
					}
				}
			}
		}
		return subject + " was lost after " + afLostAfterWords + " without progress."
	}
	return ""
}

// afRejectedRun says a person's Reject is on its way through this run: a
// rejected decision recorded on it, or the control plane's reject cancel.
func afRejectedRun(run factory.AgentFieldRun, tree agentfield.TreeNode) bool {
	for _, d := range run.Decisions {
		if d.Decision == factory.AgentFieldRejected {
			return true
		}
	}
	return tree.StatusReason != nil && strings.HasPrefix(strings.TrimSpace(*tree.StatusReason), factory.AgentFieldRejectCancel)
}

// cancelLostTree cancels a lost build's run, asking again a few times: a
// cancel dropped once would leave a wrongly judged or briefly unreachable
// execution running beside the Try again that follows.
func (r *afRemote) cancelLostTree(ctx context.Context, client afClient, runID string) {
	for attempt := 0; attempt < 3; attempt++ {
		cancelCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := r.cancelTreeOnce(cancelCtx, client, runID)
		cancel()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	log.Printf("factory: could not cancel lost AgentField run %s; the control plane may still be running it", runID)
}

func afLostTree(run factory.AgentFieldRun, tree agentfield.TreeNode, words string) agentfield.TreeNode {
	for i, child := range tree.Children {
		if !afEnded(child.Status) {
			tree.Children[i] = afLostTree(run, child, words)
		}
	}
	if tree.ExecutionID == "" {
		tree.ExecutionID = run.ExecutionID
	}
	tree.Status = "failed"
	tree.StatusReason = &words
	return tree
}

// progressKey includes only this run's tree and relayed transcript positions.
func (r *afRemote) progressKey(root agentfield.TreeNode) string {
	stable := afProgressTree(root)
	raw, _ := json.Marshal(stable)
	sum := sha256.New()
	_, _ = sum.Write(raw)
	r.mu.Lock()
	defer r.mu.Unlock()
	var walk func(agentfield.TreeNode)
	walk = func(n agentfield.TreeNode) {
		if m := r.files[n.ExecutionID]; m != nil {
			raw, _ := json.Marshal(m.state.Acked)
			_, _ = sum.Write([]byte(n.ExecutionID + ":"))
			_, _ = sum.Write(raw)
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(stable)
	return hex.EncodeToString(sum.Sum(nil))
}

// Reconcile checks saved live executions when the factory connects at startup.
// A connection failure leaves them for the normal follower to read later.
func (r *afRemote) Reconcile(ctx context.Context) error {
	client, _, ok := r.conn()
	if !ok {
		return nil
	}
	jobs := r.floor
	if jobs == nil {
		jobs = r.items
	}
	items, err := jobs.ListSaved()
	if err != nil {
		return err
	}
	desk, err := lease.Open(jobs, lease.Options{Now: r.now})
	if err != nil {
		return err
	}
	doors := lease.NewDoors(desk)
	for _, it := range items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if factory.JobState(it) == "done" || factory.StoppedByPerson(it) {
			continue
		}
		for _, place := range afRunPlaces(it) {
			run := place.recorded(it)
			if run == nil || run.ExecutionID == "" || !run.Ended.IsZero() {
				continue
			}
			tree, _, readErr := client.Tree(ctx, run.RunID)
			// A startup has not pulled the relay yet. Let its follower consume
			// buffered progress before applying the inactivity deadline.
			observed := *run
			observed.ProgressAt = r.clock()
			words := r.lostRun(ctx, client, observed, tree, readErr)
			if words == "" && readErr == nil && afEnded(tree.Status) && !afSucceeded(tree.Status) {
				words = afLostSubject(*run) + " ended on AgentField: " + tree.Status + "."
				if tree.StatusReason != nil && strings.TrimSpace(*tree.StatusReason) != "" {
					words = strings.TrimSpace(*tree.StatusReason)
				}
			}
			if words == "" {
				continue
			}
			ended, err := doors.EndLostAgentFieldRun(it.ID, place.step, *run, words)
			if err != nil {
				return err
			}
			if ended {
				r.cancelLostTree(ctx, client, run.RunID)
				_ = r.meter.settle(jobs, it.ID)
			}
		}
	}
	return nil
}

func afRunPlaces(it factory.Item) []afPlace {
	places := []afPlace{{}}
	for step := range it.AgentFieldSteps {
		places = append(places, afPlace{step: step})
	}
	return places
}

// Elapsed time and sibling order are not evidence of work. A control plane
// may update durations while an orphaned execution keeps saying running.
func afProgressTree(root agentfield.TreeNode) agentfield.TreeNode {
	root.DurationMS = nil
	children := make([]agentfield.TreeNode, len(root.Children))
	for i, child := range root.Children {
		children[i] = afProgressTree(child)
	}
	sort.Slice(children, func(i, j int) bool { return children[i].ExecutionID < children[j].ExecutionID })
	root.Children = children
	return root
}
