package serve

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

type taskRetryQuote struct {
	ws, task, person string
	rev              int
	wsRev            int
	input            api.TaskRetry
	fileRevs         []int
	expires          time.Time
	triggerID        string
}

func (q taskRetryQuote) matches(other taskRetryQuote) bool {
	return q.ws == other.ws && q.task == other.task && q.person == other.person &&
		q.rev == other.rev && q.wsRev == other.wsRev && q.input.Model == other.input.Model &&
		q.input.CapUSD == other.input.CapUSD && q.input.Scope == other.input.Scope &&
		slices.Equal(q.input.FileRequirements, other.input.FileRequirements) &&
		slices.Equal(q.input.FileIDs, other.input.FileIDs) && slices.Equal(q.fileRevs, other.fileRevs)
}

type taskRetryQuotes struct {
	sync.Mutex
	items map[string]taskRetryQuote
}

var errRetryQuote = errors.New("approve a current estimate for these exact retry inputs")

func (h *Handler) retryEstimate(w http.ResponseWriter, r *http.Request) {
	h.workstreamTaskRetry(w, r, true)
}

func (h *Handler) retryTask(w http.ResponseWriter, r *http.Request) {
	h.workstreamTaskRetry(w, r, false)
}

func (h *Handler) workstreamTaskRetry(w http.ResponseWriter, r *http.Request, estimate bool) {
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
	var input api.TaskRetry
	if !h.decode(w, r, &input, false) {
		return
	}
	if input.Model == "" || !factory.ModelID(input.Model) || input.CapUSD <= 0 || math.IsNaN(input.CapUSD) ||
		math.IsInf(input.CapUSD, 0) || input.Scope != "project" || len(input.FileIDs) > 32 {
		h.fail(w, http.StatusUnprocessableEntity, "name a model, positive cap and project scope with at most 32 file IDs")
		return
	}
	if len(input.FileRequirements) > 0 && (!estimate || len(input.FileIDs) > 0 || !cleanRetryRequirements(input.FileRequirements)) {
		h.fail(w, http.StatusUnprocessableEntity, "estimate named retry files separately from explicit file IDs")
		return
	}
	slices.Sort(input.FileIDs)
	input.FileIDs = slices.Compact(input.FileIDs)
	q := taskRetryQuote{ws: ws.ID, task: r.PathValue("tid"), person: v.Handle, rev: rev, wsRev: ws.Rev, input: input}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	if estimate {
		tasks, err := h.readTasks(r, ws)
		if h.failed(w, err) {
			return
		}
		t, err := checkTaskRetry(tasks, q, taskActor(v, ws))
		if h.taskRefused(w, err) {
			return
		}
		if err := h.retryFiles(&q); h.taskRefused(w, err) {
			return
		}
		h.quoteTaskRetry(w, r, ws, q, t)
		return
	}

	result, err := h.applyTaskRetry(ws, v, h.taskBy(r, v), jobs, q)
	if errors.Is(err, errRetryQuote) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.taskRefused(w, err) {
		return
	}
	h.publishTasks(ws, h.orgActor(r), result.Task)
	result.Task = taskForClient(r, nameTask(h.personNames(), result.Task))
	h.write(w, http.StatusOK, result)
}

func checkTaskRetry(tasks []factory.WorkstreamTask, q taskRetryQuote, actor factory.TaskActor) (factory.WorkstreamTask, error) {
	t, found := findTask(tasks, q.task)
	switch {
	case !found:
		return t, store.ErrTaskGone
	case t.Rev != q.rev:
		return t, store.ErrTaskStale
	case !factory.MayStop(t, actor):
		return t, factory.ErrTaskNotStopper
	case t.State != factory.TaskFailed:
		return t, factory.TaskInvalid("retry requires a failed task")
	case t.DoneBy.Kind != factory.TaskByAfi:
		return t, factory.TaskInvalid("this retry route requires an Afi task")
	case t.Ask != nil || len(t.Asks) > 0 || len(factory.UnfinishedWaits(t, tasks)) > 0:
		return t, factory.TaskInvalid("resolve the task's open Asks and dependencies before retrying")
	}
	return t, nil
}

func (h *Handler) retryFiles(q *taskRetryQuote) error {
	if len(q.input.FileIDs) == 0 {
		return nil
	}
	files, err := h.config.Store.WorkstreamFiles(q.ws)
	if err != nil {
		return err
	}
	q.fileRevs = make([]int, 0, len(q.input.FileIDs))
	for _, id := range q.input.FileIDs {
		f, ok := files[id]
		if !ok || f.DeletedAt != nil || f.Kind == factory.FileFolder {
			return factory.TaskInvalid("each retry input must name a readable file in the project")
		}
		q.fileRevs = append(q.fileRevs, f.Rev)
	}
	return nil
}

func retryInputs(ids []string) []factory.TaskBriefInput {
	inputs := make([]factory.TaskBriefInput, 0, len(ids))
	for _, id := range ids {
		inputs = append(inputs, factory.TaskBriefInput{Kind: factory.TaskInputFile, ID: id, Why: "approved retry input"})
	}
	return inputs
}

func (h *Handler) retryBudget(ws factory.OrgWorkstream, cap float64) error {
	if cap > taskSpendCap(ws) {
		return factory.TaskInvalid("the retry cap exceeds the project's per-run limit")
	}
	if h.overBudget(ws.ID, cap) || h.checkOrgMonthlyCap(cap) != nil {
		return factory.TaskInvalid("the retry cap exceeds the available budget")
	}
	return nil
}

func (h *Handler) quoteTaskRetry(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, q taskRetryQuote, t factory.WorkstreamTask) {
	if h.taskRefused(w, h.retryBudget(ws, q.input.CapUSD)) {
		return
	}
	// The estimate uses the same packet as the run. The estimating door has
	// no run task, so reading it does not change file usage or the task.
	door := &agentDoor{h: h, id: ws.ID, asker: q.person}
	packet, _ := h.taskPacket(r.Context(), door, t.ID, taskWords(t), retryInputs(q.input.FileIDs)...)
	price, ok := h.commentTurnPrice(w, r, commentTurn{model: q.input.Model}, packet)
	if !ok {
		return
	}
	if price > q.input.CapUSD {
		h.fail(w, http.StatusUnprocessableEntity, "the retry estimate exceeds the approved cap")
		return
	}
	h.issueTaskRetryQuote(w, q, price)
}

func (h *Handler) issueTaskRetryQuote(w http.ResponseWriter, q taskRetryQuote, price float64) {
	now := h.clock()
	q.expires = now.Add(2 * time.Minute)
	id := h.newTaskID("quote_")()
	quotes := &h.taskRetryQuotes
	quotes.Lock()
	for id, old := range quotes.items {
		if !now.Before(old.expires) {
			delete(quotes.items, id)
		}
	}
	if len(quotes.items) >= 128 {
		quotes.Unlock()
		h.fail(w, http.StatusTooManyRequests, "too many pending retry estimates")
		return
	}
	if quotes.items == nil {
		quotes.items = make(map[string]taskRetryQuote)
	}
	quotes.items[id] = q
	quotes.Unlock()
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.TaskRetryEstimate
	}{h.factory, api.TaskRetryEstimate{QuoteID: id, USD: price, CapUSD: q.input.CapUSD, ExpiresAt: q.expires}})
}

func (h *Handler) applyTaskRetry(ws factory.OrgWorkstream, v wsViewer, by factory.TaskEventBy, jobs map[int]factory.Item, q taskRetryQuote) (out api.TaskRetryResult, err error) {
	if err := h.retryBudget(ws, q.input.CapUSD); err != nil {
		return out, err
	}
	quotes := &h.taskRetryQuotes
	quotes.Lock()
	defer quotes.Unlock()
	now := h.clock().UTC()
	key := taskRunKey{ws.ID, q.task}
	committed := make(chan bool, 1)
	launched := false
	defer func() {
		if launched {
			committed <- err == nil
		}
	}()
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		fresh, exists, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return err
		}
		if q.triggerID != "" {
			var joined bool
			v, joined = h.triggerPerson(q.person)
			if !joined {
				return factory.ErrTaskNotStopper
			}
		} else {
			v.acc = h.access()
		}
		if !exists || !v.canSee(fresh) {
			return store.ErrTaskGone
		}
		if fresh.ArchivedAt != nil || !v.canWrite(fresh) {
			return factory.ErrTaskNotStopper
		}
		if fresh.Rev != q.wsRev {
			return errRetryQuote
		}
		all, err := readTasksIn(tw, fresh, jobs)
		if err != nil {
			return err
		}
		t, err := checkTaskRetry(all, q, taskActor(v, fresh))
		if err != nil {
			return err
		}
		expectedFiles := q.fileRevs
		if err := h.retryFiles(&q); err != nil {
			return err
		}
		if q.triggerID != "" && !slices.Equal(expectedFiles, q.fileRevs) {
			return errRetryQuote
		}
		if q.triggerID == "" {
			if t.RetryTrigger != nil && t.RetryTrigger.State == "armed" {
				return factory.TaskInvalid("cancel the armed retry before starting a different attempt")
			}
			approved, ok := quotes.items[q.input.QuoteID]
			if !ok || !h.clock().Before(approved.expires) || !q.matches(approved) {
				return errRetryQuote
			}
		} else if err := h.checkRetryTrigger(t, q); err != nil {
			return err
		}
		state, reason := factory.TaskRunning, ""
		change, err := factory.ApplyPatch(t, factory.TaskPatch{State: &state, StateReason: &reason}, taskActor(v, fresh), by, all, h.newTaskID("te_"), now)
		if err != nil {
			return err
		}
		attempt := factory.TaskRetryAttempt{
			ID: h.newTaskID("attempt_")(), Model: q.input.Model, CapUSD: q.input.CapUSD,
			StartedAt: now.Format(time.RFC3339Nano), PriorReason: t.StateReason,
			Scope: q.input.Scope, FileIDs: q.input.FileIDs,
			PriorResults: slices.Clone(t.Results), PriorCheck: t.Check, PriorHandoff: t.Handoff,
		}
		change.Task.RetryAttempts = append(slices.Clone(t.RetryAttempts), attempt)
		change.Task.Results = []factory.TaskResult{}
		change.Task.Check, change.Task.Handoff = "", ""
		change.Task.RetryActive = true
		if q.triggerID != "" {
			trigger := *t.RetryTrigger
			trigger.State = "fired"
			change.Task.RetryTrigger = &trigger
		}
		if err := keepTask(tw, change.Task, q.rev); err != nil {
			return err
		}
		change.Events = append(change.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID,
			At: attempt.StartedAt, By: by, Kind: factory.TaskEventState, Text: "Retrying task after failure: " + t.StateReason})
		if err := tw.Append(ws.ID, change.Events...); err != nil {
			return err
		}
		out = api.TaskRetryResult{Task: change.Task, Attempt: attempt}
		run := pendingRun{key: key, ws: fresh, task: change.Task, starter: v.Handle, words: taskWords(t),
			retry: &attempt, retryFileIDs: q.input.FileIDs, retryFileRevs: q.fileRevs, retryCommit: committed}
		if err := h.launchTaskRetry(run); err != nil {
			return err
		}
		launched = true
		return nil
	})
	if err == nil {
		delete(quotes.items, q.input.QuoteID)
	}
	return out, err
}
