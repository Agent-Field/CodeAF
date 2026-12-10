package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// afLostAfter allows a long, quiet model call. A pending approval has no
// inactivity deadline; its person may take as long as they need.
const afLostAfter = 30 * time.Minute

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
		if err == nil {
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
	if treeErr == nil && afEnded(tree.Status) {
		return ""
	}
	if nodes, ok := client.(interface {
		NodeInstance(context.Context, string) string
	}); ok && run.NodeInstance != "" {
		node, _, _ := strings.Cut(run.Target, ".")
		if current := nodes.NodeInstance(ctx, node); current != "" && current != run.NodeInstance {
			return subject + " was lost when its node restarted."
		}
	}
	// A live approval is deliberate silence. Missing executions and node
	// restarts above still end it, so an orphaned approval cannot pin a slot.
	if run.Waiting != nil || tree.Status == "waiting" {
		return ""
	}
	at := run.ProgressAt
	if !at.IsZero() && r.clock().Sub(at) >= afLostAfter {
		// Read new activity before declaring silence: the tree or relay may have
		// changed since the last saved reading.
		if treeErr == nil && run.ProgressKey != "" && run.ProgressKey != r.progressKey(tree) {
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
		return subject + " was lost after 30 minutes without progress."
	}
	return ""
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
				cancelCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_ = r.cancelTreeOnce(cancelCtx, client, run.RunID)
				cancel()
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
