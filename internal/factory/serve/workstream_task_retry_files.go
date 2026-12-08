package serve

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func cleanRetryRequirements(names []string) bool {
	if len(names) == 0 || len(names) > 32 {
		return false
	}
	for i, name := range names {
		names[i] = strings.TrimSpace(name)
		if names[i] == "" || len(names[i]) > 240 {
			return false
		}
	}
	slices.Sort(names)
	return len(slices.Compact(slices.Clone(names))) == len(names)
}

func (h *Handler) retryOnFiles(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	if v.Handle == "" || v.Agent != nil || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "retry needs a signed-in person")
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.TaskRetryOnFiles
	if !h.decode(w, r, &body, false) {
		return
	}
	q := taskRetryQuote{ws: ws.ID, task: r.PathValue("tid"), person: v.Handle, rev: rev, wsRev: ws.Rev, input: body.TaskRetry}
	// The arm binds the model its estimate priced ([Handler.textModel]); a
	// pin that moved since then no longer matches and asks for a new estimate.
	q.input.Model = h.textModel(q.input.Model)
	switch body.Action {
	case "arm":
		if !cleanRetryRequirements(q.input.FileRequirements) || len(q.input.FileIDs) != 0 {
			h.fail(w, http.StatusUnprocessableEntity, "name the project files this retry should wait for")
			return
		}
	case "cancel":
	default:
		h.fail(w, http.StatusUnprocessableEntity, "action must be arm or cancel")
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	by := h.taskBy(r, v)
	quotes := &h.taskRetryQuotes
	quotes.Lock()
	defer quotes.Unlock()
	var saved factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		fresh, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return err
		}
		v.acc = h.access()
		if !found || !v.canSee(fresh) {
			return store.ErrTaskGone
		}
		if fresh.ArchivedAt != nil || !v.canWrite(fresh) {
			return factory.ErrTaskNotStopper
		}
		all, err := readTasksIn(tw, fresh, jobs)
		if err != nil {
			return err
		}
		t, found := findTask(all, q.task)
		if !found {
			return store.ErrTaskGone
		}
		if t.Rev != q.rev {
			return store.ErrTaskStale
		}
		actor := taskActor(v, fresh)
		if !factory.MayStop(t, actor) {
			return factory.ErrTaskNotStopper
		}
		var event string
		switch body.Action {
		case "arm":
			if _, err := checkTaskRetry(all, q, actor); err != nil {
				return err
			}
			door := &agentDoor{h: h, id: fresh.ID, asker: q.person}
			q.sourceScopeKey, err = door.ProjectSourceSessionKey(r.Context())
			if err != nil {
				return err
			}
			approved, found := quotes.items[q.input.QuoteID]
			if !found || fresh.Rev != q.wsRev || !h.clock().Before(approved.expires) || !q.matches(approved) {
				return errRetryQuote
			}
			if t.RetryTrigger != nil && t.RetryTrigger.State == "armed" {
				return factory.TaskInvalid("cancel the earlier trigger before arming another")
			}
			t.RetryTrigger = &factory.TaskRetryTrigger{ID: h.newTaskID("trigger_")(), State: "armed", Person: v.Handle,
				Model: q.input.Model, CapUSD: body.CapUSD, Names: q.input.FileRequirements, ArmedRev: t.Rev + 1}
			event = "Armed a retry for named project files"
		case "cancel":
			if t.RetryTrigger == nil || t.RetryTrigger.State != "armed" {
				return factory.TaskInvalid("this task has no armed retry")
			}
			trigger := *t.RetryTrigger
			trigger.State = "cancelled"
			t.RetryTrigger = &trigger
			event = "Cancelled the retry on files"
		}
		t.Rev++
		t.UpdatedAt = h.clock().UTC().Format(time.RFC3339Nano)
		if err := keepTask(tw, t, q.rev); err != nil {
			return err
		}
		saved = t
		return tw.Append(ws.ID, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID,
			At: t.UpdatedAt, By: by, Kind: factory.TaskEventState, Text: event})
	})
	if errors.Is(err, errRetryQuote) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.taskRefused(w, err) {
		return
	}
	if body.Action == "arm" {
		delete(quotes.items, q.input.QuoteID)
	}
	h.publishTasks(ws, v.Handle, saved)
	h.write(w, http.StatusOK, api.TaskRetryTriggerState{ID: saved.RetryTrigger.ID, Rev: saved.Rev, State: saved.RetryTrigger.State})
}

// triggerFiles resolves each name to exactly one live file. Ambiguous names
// keep the trigger waiting.
func (h *Handler) triggerFiles(ws factory.OrgWorkstream, names []string) ([]string, error) {
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		id := ""
		for _, f := range files {
			if f.DeletedAt != nil || f.Kind == factory.FileFolder {
				continue
			}
			fileName := f.Name
			if f.Kind == factory.FileDocument {
				page, ok := pageOf(ws, f.PageID)
				if !ok {
					continue
				}
				fileName = firstNonEmpty(page.Title, f.Name)
			}
			if fileName == name {
				if id != "" {
					return nil, nil
				}
				id = f.ID
			}
		}
		if id == "" {
			return nil, nil
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

func (h *Handler) checkRetryTrigger(ws factory.OrgWorkstream, t factory.WorkstreamTask, q taskRetryQuote) error {
	trigger := t.RetryTrigger
	if trigger == nil || trigger.ID != q.triggerID || trigger.State != "armed" || trigger.ArmedRev != t.Rev ||
		trigger.Person != q.person || trigger.CapUSD != q.input.CapUSD || trigger.Model != q.input.Model {
		return errRetryQuote
	}
	ids, err := h.triggerFiles(ws, trigger.Names)
	if err != nil {
		return err
	}
	if !slices.Equal(ids, q.input.FileIDs) {
		return errRetryQuote
	}
	return nil
}

func (h *Handler) fireRetryOnFiles(ws factory.OrgWorkstream, t factory.WorkstreamTask) {
	trigger := t.RetryTrigger
	if trigger == nil || trigger.State != "armed" || trigger.ArmedRev != t.Rev || t.State != factory.TaskFailed ||
		ws.ArchivedAt != nil || !h.serverAgentServed() || h.config.TaskCommentEstimate == nil {
		return
	}
	if t.Group != nil {
		// A task of a stopped plan waits for the plan's Start (E2); the
		// trigger stays armed for after it.
		if holds, err := h.config.Store.PlanHolds(ws.ID); err != nil || holds[t.Group.ID] != (factory.TaskPlanStop{}) {
			return
		}
	}
	v, joined := h.triggerPerson(trigger.Person)
	if !joined || !v.canWrite(ws) || !factory.MayStop(t, taskActor(v, ws)) {
		return
	}
	// A page can arrive through Pages without a Files read to materialize it.
	// Folding may write, so do it before trying to claim the trigger.
	if _, err := h.foldFiles(ws); err != nil {
		return
	}
	ids, err := h.triggerFiles(ws, trigger.Names)
	if err != nil || len(ids) == 0 || h.retryBudget(ws, trigger.CapUSD) != nil {
		return
	}
	if h.textModel(trigger.Model) != trigger.Model {
		h.stopTriggerForQuote(ws, t)
		return
	}
	q := taskRetryQuote{ws: ws.ID, wsRev: ws.Rev, task: t.ID, rev: t.Rev, person: v.Handle, triggerID: trigger.ID,
		input: api.TaskRetry{Model: trigger.Model, CapUSD: trigger.CapUSD, Scope: "project", FileIDs: ids}}
	if _, err := h.retryFiles(&q); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	q.packet, err = h.retryPacket(ctx, ws, t, &q)
	if err != nil {
		return
	}
	price, err := h.config.TaskCommentEstimate(ctx, h.orgModelKey(), trigger.Model, q.packet)
	if err != nil || price < 0 || math.IsNaN(price) || math.IsInf(price, 0) || price > trigger.CapUSD {
		return
	}
	result, err := h.applyTaskRetry(ws, v, factory.TaskEventBy{Kind: factory.TaskByPerson, ID: v.Handle, Name: h.personNames()(v.Handle)}, nil, q)
	if err == nil {
		h.publishTasks(ws, v.Handle, result.Task)
	}
}

// stopTriggerForQuote keeps an armed trigger from running on a model its
// person did not approve. The quote is not rewritten: the trigger stops,
// keeps the model it was quoted on, and its person estimates again.
func (h *Handler) stopTriggerForQuote(ws factory.OrgWorkstream, t factory.WorkstreamTask) {
	var saved factory.WorkstreamTask
	err := h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		fresh, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil || !found {
			return store.ErrTaskGone
		}
		all, err := readTasksIn(tw, fresh, nil)
		if err != nil {
			return err
		}
		cur, found := findTask(all, t.ID)
		if !found || cur.Rev != t.Rev || cur.RetryTrigger == nil || cur.RetryTrigger.ID != t.RetryTrigger.ID ||
			cur.RetryTrigger.State != "armed" {
			return store.ErrTaskStale
		}
		trigger := *cur.RetryTrigger
		trigger.State = factory.RetryTriggerNeedsQuote
		cur.RetryTrigger = &trigger
		cur.Rev++
		cur.UpdatedAt = h.clock().UTC().Format(time.RFC3339Nano)
		if err := keepTask(tw, cur, t.Rev); err != nil {
			return err
		}
		saved = cur
		return tw.Append(ws.ID, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: cur.ID, At: cur.UpdatedAt,
			By:   factory.TaskEventBy{Kind: factory.TaskByPerson, ID: trigger.Person, Name: h.personNames()(trigger.Person)},
			Kind: factory.TaskEventState, Text: "The server's model changed after this retry was approved; estimate it again"})
	})
	if err == nil {
		h.publishTasks(ws, saved.RetryTrigger.Person, saved)
	}
}

// A trigger re-enters the current access policy as the person who armed it.
func (h *Handler) triggerPerson(handle string) (Viewer, bool) {
	v := h.viewerOf(handle)
	if h.mode() == api.FactorySolo {
		v.Solo, v.Operator = true, true
		return v, v.Handle != ""
	}
	v.Operator = v.Handle != "" && v.Handle == factory.NormalizeHandle(h.operatorLogin(nil))
	joined := v.Operator || slices.ContainsFunc(h.memberList(), func(m api.Member) bool {
		return factory.NormalizeHandle(m.Handle) == v.Handle
	})
	return v, joined
}
