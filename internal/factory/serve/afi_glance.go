package serve

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// afiGlance is GET /v1/afi/glance: Afi's Today aside, read without a model.
// It reads the same tasks a workstream's task list does, in the workstreams
// the person is in, with that list's repository and hidden-task rules.
func (h *Handler) afiGlance(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	zone := r.URL.Query().Get("timezone")
	loc, err := time.LoadLocation(zone)
	if zone == "" || zone == "Local" || err != nil {
		h.fail(w, http.StatusUnprocessableEntity, "select an IANA timezone")
		return
	}
	workstreams, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	var visible []factory.OrgWorkstream
	for _, ws := range workstreams {
		if ws.ArchivedAt == nil && inWorkstream(v, ws) && v.canSee(ws) {
			visible = append(visible, ws)
		}
	}
	jobs, err := h.jobsByWorkstream(r, visible)
	if h.failed(w, err) {
		return
	}
	projectTasks := make([][]factory.WorkstreamTask, len(visible))
	leaseKeys := map[string][]string{}
	orders := map[orderKey]string{}
	for i, ws := range visible {
		got, err := h.readTasksWith(ws, jobs[ws.ID])
		if h.failed(w, err) {
			return
		}
		projectTasks[i] = got
		for _, task := range got {
			runFacts := hasAfiRun(task)
			forecast := task.State == factory.TaskRunning && afiGlanceOwns(v.Handle, task)
			if runFacts {
				leaseKeys[ws.ID] = append(leaseKeys[ws.ID], task.ID)
			}
			if forecast && (!runFacts || task.WS != ws.ID) {
				leaseKeys[task.WS] = append(leaseKeys[task.WS], task.ID)
			}
		}
		kept, err := h.config.Store.WorkstreamOrders(ws.ID)
		if h.failed(w, err) {
			return
		}
		for _, o := range kept {
			orders[orderKey{ws.ID, o.ID}] = o.Title
		}
	}
	leases := h.taskLeases(leaseKeys)
	var tasks []factory.WorkstreamTask
	for i, ws := range visible {
		h.fillRunsWith(ws.ID, projectTasks[i], leases)
		tasks = append(tasks, projectTasks[i]...)
	}
	out := afiGlanceOf(v.Handle, h.clock(), loc, tasks, orders)
	if h.failed(w, h.afiForecasts(&out, tasks, leases)) {
		return
	}
	out.Timezone = zone
	out.You.Name = h.afiPersonName(v.Handle)
	h.write(w, http.StatusOK, out)
}

// orderKey is a standing order by its workstream and id.
type orderKey struct{ ws, order string }

// afiGlanceOf sorts tasks into person's day; orders titles each standing
// order still kept. A run of an order that is gone (deleted) is not one of
// today's order runs: its task stays where it is, but the aside never lists an
// automation the person deleted, nor shows its id for want of a name.
func afiGlanceOf(person string, now time.Time, loc *time.Location, tasks []factory.WorkstreamTask, orders map[orderKey]string) api.AfiGlance {
	date := now.In(loc).Format(time.DateOnly)
	out := api.AfiGlance{Date: date, Timezone: loc.String(), OrderRuns: []api.AfiGlanceOrderRun{}, Running: []api.AfiGlanceTask{},
		DidntFinish: []api.AfiGlanceTask{}, NeedsYouBy: []api.AfiGlanceWorkstreamCount{}, You: api.AfiGlanceYou{Handle: person}}
	needs := map[string]int{}
	for _, t := range tasks {
		if title, kept := orders[orderKey{t.WS, t.CameFrom.OrderID}]; kept && t.CameFrom.OrderID != "" && afiOnDate(t.CreatedAt, date, loc) {
			out.OrderRuns = append(out.OrderRuns, api.AfiGlanceOrderRun{Workstream: t.WS, Order: t.CameFrom.OrderID, OrderTitle: title,
				Run: t.CameFrom.Run, Task: t.ID, Title: t.Title, State: t.State, At: t.CreatedAt})
		}
		// An Ask handed to this person on someone else's task is theirs to
		// answer: it counts in their Needs you, though they do not own the task
		// (walkthrough #67: a teammate's switcher showed nothing while a
		// question waited on them).
		if !afiGlanceOwns(person, t) && (t.State != factory.TaskNeeds || !afiAsksNamed(person, t)) {
			continue
		}
		switch t.State {
		case factory.TaskNeeds:
			// An Ask handed to someone else waits on them, not on the owner: the
			// task keeps its state, but it is not this person's Needs you.
			if !afiNeedsPerson(person, t) {
				continue
			}
			out.Counts.NeedsYou++
			if needs[t.WS] == 0 {
				out.NeedsYouBy = append(out.NeedsYouBy, api.AfiGlanceWorkstreamCount{Workstream: t.WS})
			}
			needs[t.WS]++
		case factory.TaskRunning:
			// Running is an agent at work (spending): a task a person does is in
			// progress, never Running (owner, 2026-12-04).
			if !afiMachineDoes(t) {
				continue
			}
			out.Counts.Running++
			out.Running = append(out.Running, api.AfiGlanceTask{Workstream: t.WS, ID: t.ID, Title: t.Title, Step: t.Step, SpendUSD: t.SpendUSD, Run: t.Run, UpdatedAt: t.UpdatedAt})
		case factory.TaskDone:
			if afiOnDate(t.DoneAt, date, loc) {
				out.Counts.FinishedToday++
			}
		case factory.TaskFailed, factory.TaskInterrupted, factory.TaskNoReport:
			if afiOnDate(t.UpdatedAt, date, loc) {
				out.Counts.DidntFinishToday++
				out.DidntFinish = append(out.DidntFinish, api.AfiGlanceTask{Workstream: t.WS, ID: t.ID, Title: t.Title, Step: t.Step, SpendUSD: t.SpendUSD, UpdatedAt: t.UpdatedAt})
			}
		case factory.TaskUpNext:
			out.Counts.UpNext++
		}
	}
	slices.SortFunc(out.OrderRuns, func(a, b api.AfiGlanceOrderRun) int {
		return cmp.Or(strings.Compare(a.At, b.At), strings.Compare(a.Task, b.Task))
	})
	newest := func(a, b api.AfiGlanceTask) int {
		return cmp.Or(strings.Compare(b.UpdatedAt, a.UpdatedAt), strings.Compare(a.ID, b.ID))
	}
	slices.SortFunc(out.Running, newest)
	slices.SortFunc(out.DidntFinish, newest)
	for i := range out.NeedsYouBy {
		out.NeedsYouBy[i].Count = needs[out.NeedsYouBy[i].Workstream]
	}
	slices.SortStableFunc(out.NeedsYouBy, func(a, b api.AfiGlanceWorkstreamCount) int { return b.Count - a.Count })
	out.Day = api.DayOf(out.Counts)
	return out
}

// afiMachineDoes is whether t runs on its own and spends: anyone but a
// person does it, or a live run is on it.
func afiMachineDoes(t factory.WorkstreamTask) bool {
	return t.DoneBy.Kind != factory.TaskByPerson || t.Run != nil && t.Run.Live
}

// afiNeedsPerson is whether a task in Needs waits on person: an open Ask they
// decide (the task's own Ask with no other decider, or one of its Asks naming
// them), or no Ask at all (the owner's own call). A task whose every open Ask
// names someone else waits on them.
func afiNeedsPerson(person string, t factory.WorkstreamTask) bool {
	asks := 0
	decides := func(d *factory.PersonRef) bool { return d == nil || factory.NormalizeHandle(d.ID) == person }
	if t.Ask != nil {
		asks++
		if decides(t.Ask.Decider) {
			return true
		}
	}
	for i := range t.Asks {
		asks++
		if decides(t.Asks[i].Decider) {
			return true
		}
	}
	return asks == 0
}

// afiAsksNamed: one of the task's open Asks names this person to decide.
func afiAsksNamed(person string, t factory.WorkstreamTask) bool {
	named := func(d *factory.PersonRef) bool { return d != nil && factory.NormalizeHandle(d.ID) == person }
	if t.Ask != nil && named(t.Ask.Decider) {
		return true
	}
	for i := range t.Asks {
		if named(t.Asks[i].Decider) {
			return true
		}
	}
	return false
}

func afiGlanceOwns(person string, t factory.WorkstreamTask) bool {
	return t.Owner.Kind == factory.TaskOwnerEveryone ||
		t.Owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(t.Owner.ID) == person
}

// afiPersonName is the member's name as the organization holds it, or "".
func (h *Handler) afiPersonName(handle string) string {
	for _, member := range h.memberList() {
		if factory.NormalizeHandle(member.Handle) == factory.NormalizeHandle(handle) {
			return member.Name
		}
	}
	return ""
}
