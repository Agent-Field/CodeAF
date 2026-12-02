package serve

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// teamOrderRunsMost is the most runs one read answers; 20 when not asked.
const teamOrderRunsMost = 100

// GET /v1/teams/{id}/order-runs?limit=N reads the standing orders kept in the
// projects the team owns or is shared on, and their newest runs, for the
// team's members and the operator. Each project must also be one the caller
// may see: private, archived and personal-space projects are left out, and a
// hidden task is never named. Agent calls are refused.
func (h *Handler) teamOrderRunRoutes() {
	h.route("/v1/teams/{id}/order-runs", map[string]http.HandlerFunc{http.MethodGet: h.listTeamOrderRuns})
}

// mayReadTeamOrderRuns is whether v, a person, is in team or is the operator.
func mayReadTeamOrderRuns(v Viewer, team string) bool {
	return v.Agent == nil && team != "" && (v.Operator || v.Teams[team])
}

func (h *Handler) listTeamOrderRuns(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, err := h.itemViewer(r)
	if h.failed(w, err) {
		return
	}
	team := r.PathValue("id")
	teams, err := h.config.Store.Teams()
	if h.failed(w, err) {
		return
	}
	if !slices.ContainsFunc(teams, func(t api.Team) bool { return t.ID == team }) {
		h.fail(w, http.StatusNotFound, "no such team")
		return
	}
	if !mayReadTeamOrderRuns(v, team) {
		h.fail(w, http.StatusForbidden, "only the team's members and the operator read its standing orders' runs")
		return
	}
	limit := 20
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, teamOrderRunsMost)
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	now := h.clock()
	out := api.TeamOrderRuns{Team: team, Orders: []api.WorkstreamOrder{}, Runs: []api.TeamOrderRun{}}
	for _, id := range teamWorkIDs(all, team, v.canSee) {
		ws := all[id]
		orders, err := h.config.Store.WorkstreamOrders(id)
		if h.failed(w, err) {
			return
		}
		if len(orders) == 0 {
			continue
		}
		for _, o := range orders {
			out.Orders = append(out.Orders, orderView(o, ws.RulesOrDefault(), now))
		}
		tasks, err := h.config.Store.WorkstreamTasks(id)
		if h.failed(w, err) {
			return
		}
		hidden, err := h.config.Store.HiddenTaskIDs(id)
		if h.failed(w, err) {
			return
		}
		out.Runs = append(out.Runs, teamOrderRunRows(ws, orders, tasks, hidden)...)
	}
	out.Runs = sortTeamOrderRuns(out.Runs, limit)
	h.write(w, http.StatusOK, out)
}

// teamOrderRunRows is each task of ws that one of its orders' runs made,
// leaving out hidden tasks and runs of an order no longer kept.
func teamOrderRunRows(ws factory.OrgWorkstream, orders []factory.WorkstreamOrder, tasks []factory.WorkstreamTask, hidden map[string]bool) []api.TeamOrderRun {
	titles := make(map[string]string, len(orders))
	for _, o := range orders {
		titles[o.ID] = o.Title
	}
	var rows []api.TeamOrderRun
	for _, t := range tasks {
		title, kept := titles[t.CameFrom.OrderID]
		if !kept || t.CameFrom.Run <= 0 || hidden[t.ID] {
			continue
		}
		rows = append(rows, api.TeamOrderRun{WS: ws.ID, WSName: ws.Name, OrderID: t.CameFrom.OrderID, OrderTitle: title,
			Run: t.CameFrom.Run, Task: t.ID, Title: t.Title, State: t.State, CreatedAt: t.CreatedAt, DoneAt: t.DoneAt})
	}
	return rows
}

// sortTeamOrderRuns is runs newest first, at most limit of them.
func sortTeamOrderRuns(runs []api.TeamOrderRun, limit int) []api.TeamOrderRun {
	slices.SortStableFunc(runs, func(a, b api.TeamOrderRun) int {
		if c := strings.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Task, b.Task)
	})
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return runs
}
