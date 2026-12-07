package serve

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
)

// ── STANDING ORDERS RUN WHEN A LINKED REPOSITORY'S CI FAILS ────────────────
//
// An order may run on "ci_failed" in place of a schedule: its trigger names a
// repository the workstream links as a source (kind repo), and the server
// reads that repository's default-branch CI every [ciWatchEvery] with the
// factory's own GitHub read grant. When the newest default-branch commit's
// checks fail, each order watching it makes ONE run for that commit, through
// the scheduled run's own path (makeOrderRun): it asks its owner "Run … now?"
// unless "Start without asking" covers what one run may spend. A CI order
// must name that per-run budget, so its price is on the order before it is
// switched on. A commit runs an order once, however many reads see it fail.
//
// A server with no GitHub read grant cannot watch CI: the order list says
// `ci_triggers: false` and making a CI order is refused (409).

// ciWatchEvery is how often the server reads watched repositories' CI.
const ciWatchEvery = 5 * time.Minute

var errCINotWatched = errors.New("this organization's server has no GitHub read access, so it cannot watch CI")

// ciWatchServed says the server can read CI: it runs orders and holds a
// GitHub read grant.
func (h *Handler) ciWatchServed(ctx context.Context) bool {
	if !h.serverAgentServed() {
		return false
	}
	token, err := h.setupToken(ctx)
	return err == nil && strings.TrimSpace(token) != ""
}

// linkedRepo is repo when ws links it as a repo source, in the source's own
// spelling of "owner/name"; ok is false otherwise.
func linkedRepo(ws factory.OrgWorkstream, repo string) (string, bool) {
	want := strings.ToLower(strings.Trim(strings.TrimSpace(repo), "/"))
	for _, src := range ws.Sources {
		if src.Kind != "repo" {
			continue
		}
		ref := strings.TrimSpace(src.Ref)
		ref = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(ref, "https://github.com/"), "github.com/"), ".git")
		ref = strings.Trim(ref, "/")
		if strings.ToLower(ref) == want {
			return ref, true
		}
	}
	return "", false
}

// scheduleCIWatch sets the next CI read, and keeps setting it until Close.
func (h *Handler) scheduleCIWatch() {
	if h.config.Store == nil {
		return
	}
	h.ordersMu.Lock()
	defer h.ordersMu.Unlock()
	if h.ordersClosed {
		return
	}
	h.ciTimer = time.AfterFunc(ciWatchEvery, func() {
		func() {
			defer guard.Recover("factory CI orders")
			ctx, cancel := context.WithTimeout(context.Background(), ciWatchEvery/2)
			defer cancel()
			h.runCIOrders(ctx, h.clock())
		}()
		h.scheduleCIWatch()
	})
}

// runCIOrders reads each watched repository's default-branch CI once and
// runs every order watching a failing commit it has not yet run for.
func (h *Handler) runCIOrders(ctx context.Context, now time.Time) {
	if h.config.Store == nil || !h.serverAgentServed() {
		return
	}
	orders, err := h.config.Store.TriggeredWorkstreamOrders()
	if err != nil || len(orders) == 0 {
		return
	}
	token, err := h.setupToken(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return
	}
	failing := map[string]string{} // repo -> failing sha, "" when passing or unread
	for _, o := range orders {
		if o.Trigger.Kind != factory.OrderTriggerCIFailed {
			continue
		}
		repo := strings.ToLower(o.Trigger.Repo)
		sha, read := failing[repo]
		if !read {
			sha = h.failingDefaultBranch(ctx, token, o.Trigger.Repo)
			failing[repo] = sha
		}
		if sha != "" {
			h.runOrderOnCI(o, sha, now)
		}
	}
}

// failingDefaultBranch is the newest default-branch commit of repo when its
// CI failed (a failed or timed-out check run, or a failing commit status),
// "" when it passes, is still running, or cannot be read.
func (h *Handler) failingDefaultBranch(ctx context.Context, token, repo string) string {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return ""
	}
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	var meta struct {
		DefaultBranch string `json:"default_branch"`
	}
	if _, err := h.setupJSON(ctx, base, token, &meta); err != nil || meta.DefaultBranch == "" {
		return ""
	}
	var head struct {
		SHA string `json:"sha"`
	}
	if _, err := h.setupJSON(ctx, base+"/commits/"+url.PathEscape(meta.DefaultBranch), token, &head); err != nil || head.SHA == "" {
		return ""
	}
	var status struct {
		State string `json:"state"`
	}
	if _, err := h.setupJSON(ctx, base+"/commits/"+head.SHA+"/status", token, &status); err == nil &&
		(status.State == "failure" || status.State == "error") {
		return head.SHA
	}
	var runs struct {
		CheckRuns []struct {
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	if _, err := h.setupJSON(ctx, base+"/commits/"+head.SHA+"/check-runs?per_page=100", token, &runs); err != nil {
		return ""
	}
	for _, run := range runs.CheckRuns {
		if run.Conclusion == "failure" || run.Conclusion == "timed_out" {
			return head.SHA
		}
	}
	return ""
}

// runOrderOnCI counts one run of o for the failing commit sha, once, and
// makes it a task. The count is kept first, so a run that cannot be made is
// passed over for that commit, never retried.
func (h *Handler) runOrderOnCI(o factory.WorkstreamOrder, sha string, now time.Time) {
	var took factory.WorkstreamOrder
	if err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(o.WS, o.ID)
		if err != nil {
			return err
		}
		next, ok := cur.RanOnCI(sha, now)
		if !ok {
			return store.ErrWorkstreamOrderChanged
		}
		took = next
		return ow.Put(took, cur.Rev)
	}); err != nil {
		return
	}
	ws, found, err := h.config.Store.Workstream(o.WS)
	if err != nil || !found || ws.ArchivedAt != nil {
		return
	}
	if _, ok := linkedRepo(ws, took.Trigger.Repo); !ok {
		return // the repository is no longer linked: nothing runs for it
	}
	_, _ = h.makeOrderRun(ws, took, now)
}
