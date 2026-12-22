package serve

import (
	"math"
	"net/http"
	"regexp"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var taskTransferToken = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)

func transferableTask(t factory.WorkstreamTask) error {
	switch t.State {
	case factory.TaskUpNext, factory.TaskNeeds, factory.TaskDone, factory.TaskFailed, factory.TaskInterrupted, factory.TaskStopped, factory.TaskNoReport:
	default:
		return factory.TaskRefused("Stop this task before moving it")
	}
	if _, job := factory.IsJobTask(t.ID); job || t.DoneBy.Kind == "factory" || t.DoneBy.Kind == "chat" || t.Parent != "" || t.RetryActive || factory.ServerOrderTask(t) {
		return factory.TaskRefused("This task stays in its current project")
	}
	// A task in review stays where its owner answers it (review round 4 of
	// PR 3170): a review is answered, and a move would end it unanswered.
	if factory.InReview(t) {
		return factory.TaskRefused(factory.ErrInReview)
	}
	if len(t.WaitingOn) != 0 {
		return factory.TaskRefused("Unlink the tasks this task waits on before moving it")
	}
	return nil
}

func (h *Handler) taskPlaceTransfer(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	if _, agent := agentCallOf(r); agent || v.Handle == "" {
		h.fail(w, http.StatusForbidden, "Moving a task is a person's action")
		return
	}
	var req store.TaskPlaceTransfer
	if !h.readFileJSON(w, r, &req) {
		return
	}
	id := r.PathValue("tid")
	if !taskTransferToken.MatchString(req.Token) || req.Rev < 1 || req.Rev == math.MaxInt || (req.Action == "prepare" || req.Action == "accept") != (req.Payload != nil) {
		h.fail(w, http.StatusUnprocessableEntity, "This task move needs its original approval and revision")
		return
	}
	if req.Person != v.Handle {
		h.fail(w, http.StatusForbidden, "This task move was approved by another account")
		return
	}
	if req.Payload != nil {
		t := &req.Payload.Task
		if t.ID != id || t.Rev != req.Rev {
			h.fail(w, http.StatusUnprocessableEntity, "The transferred task has a different identity or revision")
			return
		}
		if h.taskRefused(w, transferableTask(*t)) {
			return
		}
		t.WS, t.Rev = ws.ID, req.Rev+1
		if t.Owner.Kind == "person" && t.Owner.ID == "you" {
			t.Owner.ID, t.Owner.Name = v.Handle, h.personNames()(v.Handle)
		}
		if t.DoneBy.Kind == "person" && t.DoneBy.ID == "you" {
			t.DoneBy.ID, t.DoneBy.Name = v.Handle, h.personNames()(v.Handle)
		}
		if h.taskRefused(w, factory.CheckTask(*t, nil)) {
			return
		}
		for _, event := range req.Payload.Events {
			if event.Task != id || event.ID == "" {
				h.fail(w, http.StatusUnprocessableEntity, "The transferred thread contains a line from another task")
				return
			}
		}
	}
	// Read before the write: who moves it, and the project's people.
	mover, people := factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}, 0
	if req.Payload != nil {
		people = len(h.wsPeopleNames(ws))
	}
	out, err := h.config.Store.TransferTask(ws.ID, id, v.Handle, req, func(current factory.OrgWorkstream, task *factory.WorkstreamTask) error {
		if !v.canSee(current) {
			return errWorkstreamGone
		}
		if current.ArchivedAt != nil {
			return errWorkstreamArchived
		}
		if !v.canWrite(current) || ((req.Action == "prepare" || req.Action == "accept") && (!v.canGovern(current) || current.Space)) {
			return errWorkstreamNoWrite
		}
		if task == nil {
			return nil
		}
		if !factory.MayStop(*task, taskActor(v, current)) {
			return factory.TaskRefused("Only the owner or whoever looks after this project can move the task")
		}
		if h.taskTurnRunning(current.ID, task.ID) {
			return factory.TaskRefused("Stop this task before moving it")
		}
		if err := transferableTask(*task); err != nil {
			return err
		}
		// The server's own questions stay where their answers act: a task
		// leaving with one could arrive with it dropped or rewritten.
		if factory.ServerAskOpen(*task) {
			return factory.TaskRefused(factory.ErrMovedServerAsk)
		}
		return nil
	}, func(record *store.TaskRecord) error {
		return h.admitMoved(v, mover, ws, people, record, &req.Payload.Task, &req.Payload.Events)
	})
	if h.taskRefused(w, err) {
		return
	}
	if req.Action == "accept" || req.Action == "release" {
		h.publishWorkstreamPart(ws, api.PartTasks, id, h.orgActor(r), req.Rev+1, req.Action == "release")
	}
	if out != nil {
		r = h.withJobSight(r)
		out.Task = h.taskForViewer(r, out.Task)
		out.Events = h.taskEventsForClient(r, out.Events)
	}
	h.write(w, http.StatusOK, map[string]any{"payload": out})
}

// admitMoved is the move door, for a place transfer and an import alike: t,
// with its thread, moved by v (mover) into ws, of people people, given this
// server's own record of it (nil for none), as ws keeps it. The document is
// the client's: from anyone but the task's owner it arrives as this server
// last kept it (factory.MovedIn), reviewed where it was reviewed, it may not
// make Afi's work done, and its questions are asked when they arrive.
func (h *Handler) admitMoved(v wsViewer, mover factory.PersonRef, ws factory.OrgWorkstream, people int, record *store.TaskRecord, t *factory.WorkstreamTask, thread *[]factory.WorkstreamTaskEvent) error {
	var kept *factory.MovedRecord
	if record != nil {
		from, left, found, err := h.reviewPlaceOf(record.Task.WS)
		if err != nil {
			return err
		}
		// A RECORD IS ONLY FOR WHOEVER COULD READ IT (review round 7 of PR
		// 3170): a released task's receipt, thread and all, was adopted by a
		// mover who could never open its project, whose copy then kept its
		// owner from bringing it back. Now that move is answered as for no
		// task at all, and keeps nothing.
		if !mayReadRecord(v, record, left, found) {
			return store.ErrTaskGone
		}
		if record.Held {
			return factory.TaskRefused(factory.ErrMovedStillHere)
		}
		kept = &factory.MovedRecord{Task: record.Task, Events: record.Events, From: from, Receipt: !record.Kept, ReleasedBy: record.ReleasedBy}
	}
	to := factory.ReviewPlace{Rules: ws.RulesOrDefault(), People: people, OwnerEdits: h.ownerEdits(t.Owner, ws)}
	admitted, events, err := factory.MovedIn(*t, *thread, mover, kept, to)
	if err != nil {
		return err
	}
	*t, *thread = admitted, events
	factory.StampMovedAsks(t, h.clock().UTC().Format(time.RFC3339Nano))
	return nil
}

// reviewPlaceOf is the project id as factory.CheckMoveTo reads where a task
// left: its rules and its number of people, with the project itself (found).
// A project gone since is read as one that reviews every finished Afi task,
// so its going spares none.
func (h *Handler) reviewPlaceOf(id string) (factory.ReviewPlace, factory.OrgWorkstream, bool, error) {
	from, found, err := h.config.Store.Workstream(id)
	if err != nil {
		return factory.ReviewPlace{}, from, false, err
	}
	if !found {
		return factory.ReviewPlace{Rules: factory.WorkstreamRules{AcceptsAgentWork: factory.AcceptsAgentWorkOwner}}, from, false, nil
	}
	return factory.ReviewPlace{Rules: from.RulesOrDefault(), People: len(h.wsPeopleNames(from)), OwnerEdits: true}, from, true, nil
}

// mayReadRecord is whether v may have this server's record of a moved task:
// they can see the project it is in or left (left, when found), or they are
// the task's owner, or released it. The owner and whoever released it hold
// the receipt already, so losing the project since keeps neither from their
// own task (review round 8 of PR 3170: an owner removed from the project it
// left was answered 404 moving it).
func mayReadRecord(v wsViewer, record *store.TaskRecord, left factory.OrgWorkstream, found bool) bool {
	if found && v.canSee(left) {
		return true
	}
	me := factory.NormalizeHandle(v.Handle)
	owner := record.Task.Owner
	return me != "" && ((owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(owner.ID) == me) ||
		(!record.Kept && factory.NormalizeHandle(record.ReleasedBy) == me))
}

// ownerEdits is whether owner, a task's owner, may edit ws: always, for a task
// that is everyone's.
func (h *Handler) ownerEdits(owner factory.TaskOwner, ws factory.OrgWorkstream) bool {
	return owner.Kind != factory.TaskOwnerPerson || h.viewerOf(factory.NormalizeHandle(owner.ID)).canWrite(ws)
}
