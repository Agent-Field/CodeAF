package serve

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── START WHAT'S READY, ACROSS PROJECTS (E8) ───────────────────────────────
//
// POST /v1/tasks/start_ready starts, in one call, every ready task in the
// caller's scope across the projects they are in: for "mine", the tasks they
// own and the tasks their own agents do. A task is ready when it is up next,
// an agent does it and nothing it waits on is unfinished. Each start is the
// Start a person presses on one task (startTask), as the caller, so every
// rule that holds there holds here: the run limits queue what is over them
// (never refused, never bypassed), a budget or monthly limit already reached
// leaves the task out, a stopped plan waits for its own Start, and a call an
// agent makes starts nothing (a person approves agent starts). What is not
// started is named with why. A dry run walks the same tasks in the same order
// and answers the same lists without starting anything, predicting which
// starts would wait for a place.

// startReadyDetail is the record's detail for a project's starts.
const startReadyDetail = "start what's ready"

func (h *Handler) startReady(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	me := factory.NormalizeHandle(v.Handle)
	if me == "" {
		h.fail(w, http.StatusForbidden, "start what's ready is a person's: sign in first")
		return
	}
	var body api.StartReady
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Scope != api.StartReadyMine {
		h.fail(w, http.StatusUnprocessableEntity, `scope is "mine"`)
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	var scope []factory.OrgWorkstream
	for _, ws := range all {
		if ws.ArchivedAt == nil && inWorkstream(v, ws) && v.canSee(ws) && (len(body.Workstreams) == 0 || slices.Contains(body.Workstreams, ws.ID)) {
			scope = append(scope, ws)
		}
	}
	// Oldest project first, the way the Work list reads; same-moment
	// projects by name, then id, so a dry run and the start agree.
	slices.SortFunc(scope, func(a, b factory.OrgWorkstream) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	agents, err := h.config.Store.OrgAgents()
	if h.failed(w, err) {
		return
	}
	mine := func(t factory.WorkstreamTask) bool {
		if t.Owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(t.Owner.ID) == me {
			return true
		}
		id := t.DoneBy.AgentID
		if t.DoneBy.Kind == factory.TaskByCrew {
			id = t.DoneBy.CrewID
		}
		a, ok := agents[id]
		return id != "" && ok && factory.NormalizeHandle(a.Owner) == me
	}
	jobs, err := h.jobsByWorkstream(r, scope)
	if h.failed(w, err) {
		return
	}
	_, agentCall := agentCallOf(r)
	byAgent := agentCall || isBotCall(r)
	room := h.startRoom()
	out := api.StartReadyResult{DryRun: body.DryRun, Started: []api.ReadyTask{}, LeftOut: []api.ReadyTask{}}
	for _, ws := range scope {
		tasks, err := h.readTasksWith(ws, jobs[ws.ID])
		if err != nil {
			// One project that cannot be read leaves the rest to start.
			continue
		}
		h.fillPlanHolds(ws.ID, tasks)
		spendStop := h.spendStopsStarts(ws)
		var started []factory.WorkstreamTask
		for _, t := range tasks {
			if t.State != factory.TaskUpNext || t.ArchivedAt != "" || !mine(t) {
				continue
			}
			item := api.ReadyTask{WS: ws.ID, WSName: ws.Name, ID: t.ID, Title: t.Title}
			if t.Group != nil {
				item.Group = t.Group.ID
			}
			if reason, detail, waits := h.leftOutWhy(ws, v, t, tasks, byAgent, spendStop); reason != "" {
				item.Reason, item.Detail, item.WaitsOn = reason, detail, waits
				out.LeftOut = append(out.LeftOut, item)
				continue
			}
			if body.DryRun {
				item.Queued = !room.take(ws.ID)
				out.Started = append(out.Started, item)
				continue
			}
			got, err := h.startTask(r, ws, v, jobs[ws.ID], t.ID)
			if err != nil {
				item.Reason, item.Detail = startRefusedWhy(err)
				out.LeftOut = append(out.LeftOut, item)
				continue
			}
			item.Place = h.agentDesk.place(taskRunKey{ws.ID, t.ID})
			item.Queued = item.Place > 0
			out.Started = append(out.Started, item)
			started = append(started, got)
		}
		if len(started) > 0 {
			h.recordWorkstream(r, ws.ID, "started tasks", startReadyDetail)
			h.publishTasks(ws, h.orgActor(r), started...)
		}
	}
	h.write(w, http.StatusOK, out)
}

// leftOutWhy is why t is not started now, in the order a person would fix it,
// or "" when it can start. byAgent is a call an agent made; spendStop is the
// project's spending refusal, if any.
func (h *Handler) leftOutWhy(ws factory.OrgWorkstream, v Viewer, t factory.WorkstreamTask, all []factory.WorkstreamTask, byAgent bool, spendStop string) (reason, detail string, waits []string) {
	switch {
	case !v.canWrite(ws):
		return api.LeftOutNotAllowed, "You can see " + ws.Name + " but not change it", nil
	case t.PlanStopped != nil:
		return api.LeftOutPlanStopped, "Its plan was stopped by " + firstNonEmpty(t.PlanStopped.By.Name, t.PlanStopped.By.ID) + "; start the plan to go on", nil
	}
	if open := factory.UnfinishedWaits(t, all); len(open) > 0 {
		titles := make([]string, 0, len(open))
		for _, o := range open {
			waits, titles = append(waits, o.ID), append(titles, o.Title)
		}
		return api.LeftOutWaitsOn, "Waits on " + strings.Join(titles, ", "), waits
	}
	switch t.DoneBy.Kind {
	case factory.TaskByFactory:
		return api.LeftOutFactory, "Starts at the Factory", nil
	case factory.TaskByPerson:
		return api.LeftOutPerson, firstNonEmpty(t.DoneBy.Name, t.DoneBy.ID) + " does this one", nil
	case factory.TaskByAgent:
		if _, ok := h.workstreamAgent(ws, t.DoneBy.AgentID); !ok {
			return api.LeftOutNeedsDoer, errAgentNotHere.Error(), nil
		}
	case factory.TaskByCrew:
		if _, ok := h.taskCrew(ws, t.DoneBy.CrewID); !ok {
			return api.LeftOutNeedsDoer, errCrewNotHere.Error(), nil
		}
	}
	if !factory.AgentDoes(t) {
		return api.LeftOutPerson, "A person does this one", nil
	}
	switch {
	case byAgent:
		return api.LeftOutNeedsApproval, "An agent asked: a person starts it", nil
	case ws.AgentPause != nil:
		return api.LeftOutAgentPaused, errAgentPaused.Error(), nil
	case !h.serverAgentServed():
		return api.LeftOutNoRunner, errTaskNoRunner.Error(), nil
	case spendStop != "":
		return api.LeftOutOverBudget, spendStop, nil
	}
	if crew := taskCrewID(t); crew != "" {
		if err := h.checkCrewMonthlyCap(crew, 0); err != nil {
			return api.LeftOutOverBudget, err.Error(), nil
		}
	}
	return "", "", nil
}

// spendStopsStarts is why ws's runs would pause at once: its budget, its
// team's or project's monthly limit, or the organization's monthly limit is
// already reached. "" when none is.
func (h *Handler) spendStopsStarts(ws factory.OrgWorkstream) string {
	if h.overBudget(ws.ID, 0) {
		return ws.Name + " has spent its budget"
	}
	if err := h.checkProjectMonthlyCap(ws.ID, 0); err != nil {
		return err.Error()
	}
	if err := h.checkOrgMonthlyCap(0); err != nil {
		return err.Error()
	}
	return ""
}

// taskCrewID is the crew whose monthly limit t's run answers to, if any.
func taskCrewID(t factory.WorkstreamTask) string {
	switch {
	case t.DoneBy.Kind == factory.TaskByCrew:
		return t.DoneBy.CrewID
	case t.DoneBy.Kind == factory.TaskByAgent && t.DoneBy.Crew:
		return t.DoneBy.AgentID
	}
	return ""
}

// startRefusedWhy is the reason a start the doer refused leaves its task out.
func startRefusedWhy(err error) (string, string) {
	switch {
	case errors.Is(err, errTaskBusy):
		return api.LeftOutBusy, err.Error()
	case errors.Is(err, errTaskNoRunner):
		return api.LeftOutNoRunner, err.Error()
	case errors.Is(err, errAgentPaused):
		return api.LeftOutAgentPaused, err.Error()
	case errors.Is(err, errAgentNotHere), errors.Is(err, errCrewNotHere):
		return api.LeftOutNeedsDoer, err.Error()
	case errors.Is(err, errBotRun):
		return api.LeftOutNeedsApproval, err.Error()
	}
	return api.LeftOutRefused, err.Error()
}

// startRoom predicts, for a dry run, which starts the run limits would queue:
// the runs going now, then each predicted start taking a place in order.
type startRoom struct {
	org     int
	ws      map[string]int
	waiting map[string]bool
}

func (h *Handler) startRoom() *startRoom {
	d := &h.agentDesk
	d.mu.Lock()
	defer d.mu.Unlock()
	room := &startRoom{org: d.runningInLocked(""), ws: map[string]int{}, waiting: map[string]bool{}}
	for k := range d.tasks {
		room.ws[k.ws]++
	}
	for _, q := range d.queue {
		room.waiting[q.key.ws] = true
	}
	return room
}

// take is whether a start in ws would run at once; one that would not waits,
// and so does every later start in ws (the queue is first come, first served).
func (s *startRoom) take(ws string) bool {
	if s.waiting[ws] || s.org >= taskRunsPerOrg || s.ws[ws] >= taskRunsPerWorkstream {
		s.waiting[ws] = true
		return false
	}
	s.org++
	s.ws[ws]++
	return true
}
