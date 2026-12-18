package serve

// A merge requires a person's explicit, versioned review. Undo can withdraw
// that consent before dispatch. Neither a timer nor a rule can create it.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// mergeJob is POST /v1/jobs/{id}/merge.
func (h *Handler) mergeJob(w http.ResponseWriter, r *http.Request, it factory.Item) {
	// A delegated request can carry its user's handle, but never their review.
	if _, agent := agentCallOf(r); agent || r.Context().Value(workerKey{}) != nil || r.Context().Value(phoneDecisionContext{}) != nil {
		h.fail(w, http.StatusForbidden, factory.MergeReviewRequired)
		return
	}
	var body api.MergeConfirmation
	if !h.decode(w, r, &body, true) || !h.fresh(w, r, it, "merge", body.Expect) || !h.owns(w, r, it) {
		return
	}
	if h.config.Store == nil || h.workers == nil || h.workers.desk == nil {
		h.fail(w, http.StatusServiceUnavailable, "this factory has no runner to merge with")
		return
	}
	who, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	who = factory.NormalizeHandle(who)
	if who == "" {
		h.fail(w, http.StatusUnprocessableEntity, "Sign in to GitHub before merging this job")
		return
	}
	if h.mode() == api.FactoryTeam && it.Person() == "" {
		h.fail(w, http.StatusForbidden, "Assign this job before confirming its merge.")
		return
	}
	v := factory.MergeGate(it, factory.MergeAsk{By: who})
	if !v.OK {
		h.refuse(w, http.StatusConflict, v.Why, "merge_refused", "", nil, factory.JobState(it))
		return
	}
	now := h.clock().UTC()
	m := factory.MergeRun{
		State: factory.MergeAsked, By: who, Rule: v.Rule, Method: mergeMethod(it), At: now, UndoUntil: now.Add(factory.MergeUndo),
		Confirmed: body.Confirmed, Repo: body.Repo, PR: body.PR, BaseBranch: body.BaseBranch, Commit: body.Commit,
	}
	if body.Expect == nil || body.Expect.Version == nil || *body.Expect.Version < 1 {
		h.refuse(w, http.StatusConflict, factory.MergeReviewRequired, "merge_refused", "", nil, factory.JobState(it))
		return
	}
	if err := m.CheckReview(it, m.Commit); err != nil {
		h.refuse(w, http.StatusConflict, err.Error(), "merge_refused", "", nil, factory.JobState(it))
		return
	}
	if h.config.Record == nil {
		h.fail(w, http.StatusServiceUnavailable, "cannot record a merge confirmation")
		return
	}
	// Record before saving consent, and only against the reviewed revision.
	// A second submission or a change since the read cannot renew the timer.
	err = h.config.Store.UpdateExpected(it.ID, *body.Expect.Version, func(cur *factory.Item) error {
		if err := m.CheckReview(*cur, m.Commit); err != nil {
			return err
		}
		if _, err := h.config.Record.Append(r.Context(), record.Event{Kind: record.MergeAsked, Job: it.ID, Handle: who, Commit: m.Commit, Detail: "Confirmed " + m.Target()}); err != nil {
			return err
		}
		cur.Merging = &m
		return nil
	})
	if err != nil {
		if latest, ok := h.findJob(w, r); ok && h.fresh(w, r, latest, "merge", body.Expect) {
			h.failed(w, err)
		}
		return
	}
	h.scheduleJobTimer()
	h.write(w, http.StatusOK, struct {
		Factory   api.Factory   `json:"factory"`
		Merge     *api.JobMerge `json:"merge"`
		UndoUntil time.Time     `json:"undo_until"`
	}{h.factory, api.FromItem(withMerging(it, m)).Merge, m.UndoUntil})
}

func withMerging(it factory.Item, m factory.MergeRun) factory.Item {
	it.Merging = &m
	return it
}

// mergeMethod is the method the job's pinned pipeline names, "" for the
// repository's own choice.
func mergeMethod(it factory.Item) string {
	if it.MergePolicy != nil {
		return it.MergePolicy.Method
	}
	return ""
}

// settleMerges sends only human confirmations whose Undo period ended.
func (h *Handler) settleMerges(items []factory.Item) error {
	if h.config.Store == nil || h.workers == nil || h.workers.desk == nil {
		return nil
	}
	now := h.clock().UTC()
	var due []factory.Item
	for _, it := range items {
		if m := it.Merging; m != nil && m.State == factory.MergeAsked && !now.Before(m.UndoUntil) {
			due = append(due, it)
		}
	}
	if len(due) == 0 {
		return nil
	}
	unlock, err := h.lockConsent()
	if err != nil {
		return err
	}
	defer unlock()
	doors := lease.NewDoors(h.workers.desk)
	for _, stale := range due {
		it, err := h.config.Store.GetSaved(stale.ID)
		if err != nil {
			return err
		}
		if err := h.sendMerge(doors, it, now); err != nil {
			return err
		}
	}
	return nil
}

// sendMerge runs the gate once more and hands a passing merge to the lease.
func (h *Handler) sendMerge(doors *lease.Doors, it factory.Item, now time.Time) error {
	ctx := context.Background()
	m := it.Merging
	if m == nil || m.State != factory.MergeAsked || now.Before(m.UndoUntil) {
		return nil
	}
	// The locked dispatch can still refuse a review after the first read.
	// Settle that job alone so unrelated approvals can proceed in this sweep.
	failed := m.Recheck(it, m.Commit)
	if failed == nil {
		failed = doors.Merge(it.ID, *m)
	}
	if failed != nil {
		var refused factory.MergeRefusal
		var denied run.WriteAccessRefusal
		if !errors.As(failed, &refused) && !errors.As(failed, &denied) {
			return failed
		}
		changed := errors.New("merge confirmation changed")
		err := h.config.Store.Update(it.ID, func(cur *factory.Item) error {
			if cur.Merging == nil || *cur.Merging != *m {
				return changed
			}
			cp := *cur.Merging
			cp.State, cp.Why, cp.UndoUntil = factory.MergeFailed, failed.Error(), time.Time{}
			cur.Merging = &cp
			return nil
		})
		if errors.Is(err, changed) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.config.Record != nil {
			_, _ = h.config.Record.Append(ctx, record.Event{Kind: record.MergeRefused, Job: it.ID, Handle: m.By, Commit: m.Commit, Detail: m.Target() + " · " + failed.Error()})
		}
		return nil
	}
	if h.config.Record != nil {
		_, _ = h.config.Record.Append(ctx, record.Event{Kind: record.MergeQueued, Job: it.ID, Handle: m.By, Detail: m.Target(), Commit: m.Commit})
	}
	return nil
}

// pinnedMerge keeps only the method from a legacy pipeline. Its auto and
// named rule settings never supply permission, even on older jobs.
func (h *Handler) pinnedMerge(r *http.Request, it factory.Item) *factory.MergePolicy {
	if it.Autonomy == factory.AutonomyAuto || it.Autonomy == factory.AutonomyManual {
		return nil
	}
	if h.seam.RecipeAt == nil {
		return nil
	}
	recipe, _, dir, err := h.seam.RecipeAt(it.Repo)
	if err != nil {
		return nil
	}
	if h.config.Pipeline != nil || h.config.JobPipeline != nil {
		f, err := h.jobPipeline(r.Context(), it, dir)
		if err != nil {
			return nil
		}
		recipe = f.Recipe()
	}
	p := factory.MergePolicy{Method: recipe.Merge.Method}
	if p.IsZero() {
		return nil
	}
	return &p
}
