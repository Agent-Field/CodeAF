package serve

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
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
	hosted           bool
	price            float64
	input            api.TaskRetry
	fileRevs         []int
	packet           taskRunPacket
	sourceScopeKey   string
	expires          time.Time
	triggerID        string
}

func (q taskRetryQuote) matches(other taskRetryQuote) bool {
	return q.ws == other.ws && q.task == other.task && q.person == other.person &&
		q.rev == other.rev && q.wsRev == other.wsRev && q.hosted == other.hosted && q.sourceScopeKey == other.sourceScopeKey && q.input.Model == other.input.Model &&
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
	input.Model = h.textModel(input.Model)
	slices.Sort(input.FileIDs)
	input.FileIDs = slices.Compact(input.FileIDs)
	q := taskRetryQuote{ws: ws.ID, task: r.PathValue("tid"), person: v.Handle, rev: rev, wsRev: ws.Rev, input: input}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	tasks, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return
	}
	t, err := checkTaskRetry(tasks, q, taskActor(v, ws))
	if h.taskRefused(w, err) {
		return
	}
	if _, err := h.retryFiles(&q); h.taskRefused(w, err) {
		return
	}
	q.packet, err = h.retryPacket(r.Context(), ws, t, &q)
	if errors.Is(err, errRetryQuote) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.taskRefused(w, err) {
		return
	}
	if estimate {
		h.quoteTaskRetry(w, r, ws, q)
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
	result.Task = h.taskForClient(r, nameTask(h.personNames(), result.Task))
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

func (h *Handler) retryFiles(q *taskRetryQuote) ([]factory.WorkstreamFile, error) {
	if len(q.input.FileIDs) == 0 {
		return nil, nil
	}
	scopes, err := h.projectReadScopes(q.ws)
	if err != nil {
		return nil, err
	}
	files, err := h.config.Store.WorkstreamFiles(q.ws)
	if err != nil {
		return nil, err
	}
	ws, found, err := h.config.Store.Workstream(q.ws)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errWorkstreamGone
	}
	q.fileRevs = make([]int, 0, len(q.input.FileIDs))
	selected := make([]factory.WorkstreamFile, 0, len(q.input.FileIDs))
	for _, id := range q.input.FileIDs {
		f, ok := files[id]
		page, _ := pageOf(ws, f.PageID)
		if !ok || f.DeletedAt != nil || f.Kind == factory.FileFolder || !scopes.allowsFile(f) || taskPageRestricted(page) {
			return nil, factory.TaskInvalid("each retry input must name a readable file in the project")
		}
		q.fileRevs = append(q.fileRevs, f.Rev)
		selected = append(selected, f)
	}
	return selected, nil
}

// retryPacket captures the text before admission. An explicit input must read
// successfully at the revision seen by the quote, and is rendered only once.
func (h *Handler) retryPacket(ctx context.Context, ws factory.OrgWorkstream, t factory.WorkstreamTask, q *taskRetryQuote) (taskRunPacket, error) {
	door := &agentDoor{h: h, id: ws.ID, asker: q.person, taskContext: true}
	sourceKey, err := door.ProjectSourceSessionKey(ctx)
	if err != nil {
		return taskRunPacket{}, err
	}
	q.sourceScopeKey = sourceKey
	current, err := door.Workstream(ctx)
	if err != nil {
		return taskRunPacket{}, err
	}
	ws.Decisions = current.Decisions
	inputs := make([]retryPacketInput, 0, len(q.input.FileIDs))
	for i, id := range q.input.FileIDs {
		part, name, rev, err := door.readFilePart(ctx, id, "File: ", " (approved retry input)")
		if err != nil {
			return taskRunPacket{}, factory.TaskInvalid("each retry input must name a readable file in the project")
		}
		if rev != q.fileRevs[i] {
			return taskRunPacket{}, errRetryQuote
		}
		inputs = append(inputs, retryPacketInput{id: id, name: name, part: part})
	}
	events, err := h.config.Store.WorkstreamTaskEvents(ws.ID, t.ID)
	if err != nil {
		return taskRunPacket{}, err
	}
	var answers []string
	seen := map[string]bool{}
	for i := len(events) - 1; i >= 0 && len(answers) < 12; i-- {
		e := events[i]
		if e.Kind == factory.TaskEventAnswered && e.By.Kind == factory.TaskByPerson && e.Answer != "" {
			if e.AskID != "" && seen[e.AskID] {
				continue
			}
			answers = append(answers, cutRunes(e.Question, 400)+": "+cutRunes(e.Answer, 1000))
			seen[e.AskID] = true
		}
	}
	words := taskWords(t)
	if len(answers) != 0 {
		slices.Reverse(answers)
		words += "\n\nAnswers already given by the task's people:\n- " + strings.Join(answers, "\n- ")
	}
	packet, _ := h.assembleTaskPacket(ctx, door, ws, t, words, inputs)
	return packet, nil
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

func (h *Handler) quoteTaskRetry(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, q taskRetryQuote) {
	if h.taskRefused(w, h.retryBudget(ws, q.input.CapUSD)) {
		return
	}
	price, ok := h.commentTurnPrice(w, r, commentTurn{model: q.input.Model}, q.packet.modelText())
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
	}{h.factory, api.TaskRetryEstimate{QuoteID: id, Model: q.input.Model, USD: price, CapUSD: q.input.CapUSD, ExpiresAt: q.expires}})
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
		if _, err := h.retryFiles(&q); err != nil {
			return err
		}
		if !slices.Equal(expectedFiles, q.fileRevs) {
			return errRetryQuote
		}
		if q.triggerID == "" {
			if t.RetryTrigger != nil && t.RetryTrigger.State == "armed" {
				return factory.TaskInvalid("cancel the armed retry before starting a different attempt")
			}
			approved, ok := quotes.items[q.input.QuoteID]
			if !ok || !h.clock().Before(approved.expires) || !q.matches(approved) || approved.packet != q.packet {
				return errRetryQuote
			}
		} else if err := h.checkRetryTrigger(fresh, t, q); err != nil {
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
			retry: &attempt, retryPacket: q.packet, retryScopeKey: q.sourceScopeKey, retryFileIDs: q.input.FileIDs, retryFileRevs: q.fileRevs, retryCommit: committed}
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
