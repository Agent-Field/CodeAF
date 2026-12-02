package serve

import (
	"net/http"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (h *Handler) orderRunDraftRoutes() {
	h.route("/v1/workstreams/{id}/orders/{oid}/runs/{run}/draft", map[string]http.HandlerFunc{http.MethodGet: h.orderRunDraft})
}

// orderRunDraft answers the exact pending run of one standing order. The
// viewer must see the workstream (findWorkstream) and the task the run made
// (readTasks, with the task list's repository and hidden-task rules); an
// unseen task is not found, never a different one.
func (h *Handler) orderRunDraft(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	run, err := strconv.ParseInt(r.PathValue("run"), 10, 64)
	if err != nil || run < 1 {
		h.fail(w, http.StatusUnprocessableEntity, "a run is a positive number")
		return
	}
	oid := r.PathValue("oid")
	orders, err := h.config.Store.WorkstreamOrders(ws.ID)
	if h.failed(w, err) {
		return
	}
	var title string
	found := false
	for _, o := range orders {
		if o.ID == oid {
			title, found = o.Title, true
		}
	}
	if !found {
		h.fail(w, http.StatusNotFound, "standing order not found")
		return
	}
	tasks, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return
	}
	for _, t := range tasks {
		if t.CameFrom.Kind != factory.TaskByOrder || t.CameFrom.OrderID != oid || t.CameFrom.Run != run {
			continue
		}
		h.write(w, http.StatusOK, orderRunDraftOf(t, title, taskActor(v, ws), taskFallback(ws), h.clock()))
		return
	}
	h.fail(w, http.StatusNotFound, "that run made no task you can see")
}

// orderRunDraftOf reads one order run's task into its draft. Reviewable
// only while the run waits on this run's own Ask.
func orderRunDraftOf(t factory.WorkstreamTask, title string, actor factory.TaskActor, fallback factory.Standin, now time.Time) api.OrderRunDraft {
	out := api.OrderRunDraft{Workstream: t.WS, Order: t.CameFrom.OrderID, OrderTitle: title, Run: t.CameFrom.Run,
		Task: t.ID, TaskRev: t.Rev, State: t.State, Words: taskWords(t)}
	askID := factory.OrderAskPrefix + strconv.FormatInt(t.CameFrom.Run, 10)
	for _, ask := range factory.OpenAsks(t) {
		if ask.ID != askID {
			continue
		}
		out.Ask, out.AskedAt = ask.ID, ask.AskedAt
		out.Reviewable = t.State == factory.TaskNeeds
		out.MayGo = out.Reviewable && factory.MayAnswerAsk(t, ask.ID, actor, fallback, now)
	}
	return out
}
