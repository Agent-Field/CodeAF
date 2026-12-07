package serve

import (
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// runnerOrg is PUT /v1/org/runners/{runner}: the operator makes one of their
// own runners the organization's, or their own again.
//
// IT CHANGES WHOSE NAME THE ROSTER SHOWS, NOTHING ELSE. The runner keeps its
// enroller's sign-in, takes exactly the jobs it took before (its person's,
// and unassigned work in repositories it consented to), and stays listed to
// the same people. Only the operator of a team factory may say it, and only
// of a runner the roster lists as theirs. Every refusal carries the phase
// marker: nothing was written.
func (h *Handler) runnerOrg(w http.ResponseWriter, r *http.Request) {
	var body api.RunnerOrg
	if !h.decode(w, r, &body, false) {
		return
	}
	if h.mode() != api.FactoryTeam || !h.isOperator(r) {
		h.fail(w, http.StatusForbidden, "only the organization's operator makes a runner the organization's")
		return
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	owners, machine := h.machineOwners(r, handle), r.PathValue("runner")
	mine := func(row registeredWorker) bool {
		return row.Worker.Machine == machine && slices.Contains(owners, factory.NormalizeHandle(row.Worker.Handle))
	}
	h.workers.mu.Lock()
	found := false
	for _, row := range h.workers.credentials {
		found = found || mine(row)
	}
	if found {
		clearPhase(w)
		for key, row := range h.workers.credentials {
			if mine(row) {
				row.Org = body.Org
				h.workers.credentials[key] = row
			}
		}
		err = h.workers.saveRegistry()
	}
	h.workers.mu.Unlock()
	if !found {
		h.fail(w, http.StatusNotFound, "runner not found")
		return
	}
	if h.failed(w, err) {
		return
	}
	if h.config.Record != nil {
		detail := "made the organization's runner"
		if !body.Org {
			detail = "made a personal runner again"
		}
		_, err = h.config.Record.Append(r.Context(), record.Event{Kind: record.RunnerChanged, Handle: handle, Object: "runner:" + machine, Detail: detail})
	}
	h.finish(w, err)
}
