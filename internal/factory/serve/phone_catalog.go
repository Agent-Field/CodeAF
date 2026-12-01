package serve

import "net/http"

func (h *Handler) phoneCatalogRoutes() {
	h.read("/v1/phone/library", h.listOrgLibrary)
	h.read("/v1/phone/library/{page}", h.getOrgLibrary)
	h.read("/v1/phone/library/roles", h.listOrgLibraryRoles)
	h.read("/v1/phone/library/search", h.orgPhoneSearch)
	h.read("/v1/phone/members", h.members)
	h.read("/v1/phone/agents", h.listOrgAgents)
	h.read("/v1/phone/work", h.workHome)
	h.read("/v1/phone/queue", h.queue)
	h.read("/v1/phone/jobs/{id}", h.job)
	h.read("/v1/phone/runners", h.runnersDirectory)
	h.read("/v1/phone/spending", h.spending)
	h.read("/v1/phone/spend/repos", h.spendRepos)
	h.read("/v1/phone/spend/today", h.phoneSpendToday)
	h.read("/v1/workstreams/{id}/phone/overview", h.workOverview)
	h.read("/v1/workstreams/{id}/phone/tasks", h.listWorkstreamTasks)
	h.read("/v1/workstreams/{id}/phone/tasks/{tid}", h.getWorkstreamTask)
	h.read("/v1/workstreams/{id}/phone/pages/{pid}", h.phoneWorkstreamPage)
	h.read("/v1/workstreams/{id}/phone/agents", h.listWorkstreamAgents)
}

func (h *Handler) phoneWorkstreamPage(w http.ResponseWriter, r *http.Request) {
	_, page, _, ok := h.pageOf(w, r, false)
	if ok {
		h.write(w, http.StatusOK, page)
	}
}
