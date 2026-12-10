package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) followRoutes() {
	h.route("/v1/workstreams/{id}/follows/task/{tid}/summary/quote", map[string]http.HandlerFunc{http.MethodPost: h.quoteFollowSummary})
	h.route("/v1/workstreams/{id}/follows/task/{tid}/summary", map[string]http.HandlerFunc{http.MethodPost: h.getFollowSummary})
	h.route("/v1/workstreams/{id}/follows", map[string]http.HandlerFunc{http.MethodGet: h.listFollows})
	h.route("/v1/workstreams/{id}/follows/task/{tid}", map[string]http.HandlerFunc{http.MethodPut: h.setFollow})
	h.route("/v1/workstreams/{id}/follows/task/{tid}/changes", map[string]http.HandlerFunc{http.MethodGet: h.followChanges})
	h.route("/v1/workstreams/{id}/follows/{kind}/{tid}", map[string]http.HandlerFunc{http.MethodPut: h.objectFollow})
	h.route("/v1/workstreams/{id}/follows/{kind}/{tid}/changes", map[string]http.HandlerFunc{http.MethodGet: h.objectFollowChanges})
	h.route("/v1/workstreams/{id}/follows/{kind}/{tid}/summary/quote", map[string]http.HandlerFunc{http.MethodPost: h.objectSummaryRoute(h.quoteFollowSummary)})
	h.route("/v1/workstreams/{id}/follows/{kind}/{tid}/summary", map[string]http.HandlerFunc{http.MethodPost: h.objectSummaryRoute(h.getFollowSummary)})
}

func followTaskRow(t factory.WorkstreamTask, pos store.TaskFollowPosition, on bool, who string) api.Follow {
	out := api.Follow{Kind: "task", ID: t.ID, ParentID: t.WS, Following: on, Rev: t.Rev, FollowedRev: pos.FollowedRev, ReadPosition: pos.Read, FollowedAt: pos.FollowedAt}
	if on {
		out.FollowedBy = who
	}
	return out
}

func (h *Handler) listFollows(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return
	}
	positions, err := h.config.Store.TaskFollowPositions(ws.ID, v.Handle)
	if h.failed(w, err) {
		return
	}
	objects, err := h.visibleObjectFollows(ws, v.Handle)
	if h.failed(w, err) {
		return
	}
	out := api.Follows{Follows: objects}
	if len(positions) == 0 {
		h.write(w, http.StatusOK, out)
		return
	}
	all, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return
	}
	for _, task := range all {
		if pos, follow := positions[task.ID]; follow {
			out.Follows = append(out.Follows, followTaskRow(task, pos, true, v.Handle))
		}
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) followViewer(w http.ResponseWriter, r *http.Request, v Viewer) bool {
	_, agent := agentCallOf(r)
	if v.Handle == "" || v.Agent != nil || agent {
		h.fail(w, http.StatusForbidden, "only a signed-in person can follow a task")
		return false
	}
	return true
}

func (h *Handler) setFollow(w http.ResponseWriter, r *http.Request) {
	ws, v, task, _, ok := h.oneTask(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return
	}
	if _, job := factory.IsJobTask(task.ID); job {
		h.fail(w, http.StatusUnprocessableEntity, "This route follows workstream tasks")
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.TaskFollow
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.On == nil {
		h.fail(w, http.StatusUnprocessableEntity, "on is required")
		return
	}
	if h.taskRefused(w, h.config.Store.SetTaskFollowingAt(ws.ID, task.ID, v.Handle, *body.On, rev)) {
		return
	}
	positions, err := h.config.Store.TaskFollowPositions(ws.ID, v.Handle)
	if h.failed(w, err) {
		return
	}
	pos, on := positions[task.ID]
	h.write(w, http.StatusOK, followTaskRow(task, pos, on, v.Handle))
}

func (h *Handler) followChanges(w http.ResponseWriter, r *http.Request) {
	ws, v, task, _, ok := h.oneTask(w, r)
	if !ok || !h.followViewer(w, r, v) {
		return
	}
	positions, err := h.config.Store.TaskFollowPositions(ws.ID, v.Handle)
	if h.failed(w, err) {
		return
	}
	pos, on := positions[task.ID]
	if !on {
		h.fail(w, http.StatusNotFound, "This task is not followed")
		return
	}
	changes, err := h.config.Store.VisibleTaskFollowChanges(ws.ID, task.ID, v.Handle)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, api.FollowChanges{Follow: followTaskRow(task, pos, true, v.Handle), Changes: h.taskEventsForClient(r, changes)})
	}
}

func (h *Handler) objectSummaryRoute(run http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("kind") {
		case "project", "page", "document":
			run(w, r)
		default:
			h.fail(w, http.StatusNotFound, "This item does not support summaries")
		}
	}
}
