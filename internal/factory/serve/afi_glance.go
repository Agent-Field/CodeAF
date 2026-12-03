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
	var tasks []factory.WorkstreamTask
	orders := map[orderKey]string{}
	for _, ws := range workstreams {
		if ws.ArchivedAt != nil || !inWorkstream(v, ws) || !v.canSee(ws) {
			continue
		}
		got, err := h.readTasks(r, ws)
		if h.failed(w, err) {
			return
		}
		tasks = append(tasks, got...)
		kept, err := h.config.Store.WorkstreamOrders(ws.ID)
		if h.failed(w, err) {
			return
		}
		for _, o := range kept {
			orders[orderKey{ws.ID, o.ID}] = o.Title
		}
	}
	out := afiGlanceOf(v.Handle, h.clock(), loc, tasks, orders)
	if h.failed(w, h.afiForecasts(&out, tasks)) {
		return
	}
	out.Timezone = zone
	out.You.Name = h.afiPersonName(v.Handle)
	h.write(w, http.StatusOK, out)
}

// orderKey is a standing order by its workstream and id.
type orderKey struct{ ws, order string }

// afiGlanceOf sorts tasks into person's day; orders titles each standing
// order.
func afiGlanceOf(person string, now time.Time, loc *time.Location, tasks []factory.WorkstreamTask, orders map[orderKey]string) api.AfiGlance {
	date := now.In(loc).Format(time.DateOnly)
	out := api.AfiGlance{Date: date, Timezone: loc.String(), OrderRuns: []api.AfiGlanceOrderRun{}, Running: []api.AfiGlanceTask{},
		DidntFinish: []api.AfiGlanceTask{}, NeedsYouBy: []api.AfiGlanceWorkstreamCount{}, You: api.AfiGlanceYou{Handle: person}}
	needs := map[string]int{}
	for _, t := range tasks {
		if t.CameFrom.OrderID != "" && afiOnDate(t.CreatedAt, date, loc) {
			out.OrderRuns = append(out.OrderRuns, api.AfiGlanceOrderRun{Workstream: t.WS, Order: t.CameFrom.OrderID, OrderTitle: orders[orderKey{t.WS, t.CameFrom.OrderID}],
				Run: t.CameFrom.Run, Task: t.ID, Title: t.Title, State: t.State, At: t.CreatedAt})
		}
		if t.Owner.Kind != factory.TaskOwnerEveryone && !(t.Owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(t.Owner.ID) == person) {
			continue
		}
		switch t.State {
		case factory.TaskNeeds:
			out.Counts.NeedsYou++
			if needs[t.WS] == 0 {
				out.NeedsYouBy = append(out.NeedsYouBy, api.AfiGlanceWorkstreamCount{Workstream: t.WS})
			}
			needs[t.WS]++
		case factory.TaskRunning:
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

// afiPersonName is the member's name as the organization holds it, or "".
func (h *Handler) afiPersonName(handle string) string {
	for _, member := range h.memberList() {
		if factory.NormalizeHandle(member.Handle) == factory.NormalizeHandle(handle) {
			return member.Name
		}
	}
	return ""
}
