package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// jobWorkstreamLink is the workstream a job belongs to ([Handler.jobWorkstreamID])
// and the task it is there, for the job's own read. It is nil for a job outside
// every workstream, one whose membership cannot be read, one whose workstream
// the caller may not view, and one the store keeps no workstream for. Seeing a
// job already needs view on its workstream, so naming it widens nothing; it is
// asked again here so the link can never say more than the rules let through.
// The task is left out when the workstream hid it.
func (h *Handler) jobWorkstreamLink(r *http.Request, it factory.Item) *api.JobWorkstream {
	if h.config.Store == nil || it.ID <= 0 {
		return nil
	}
	id := h.jobWorkstreamID(it)
	if id == "" || id == jobUnreadable {
		return nil
	}
	if ok, err := h.mayWorkstream(r, id, "view"); err != nil || !ok {
		return nil
	}
	ws, found, err := h.config.Store.Workstream(id)
	if err != nil || !found {
		return nil
	}
	out := &api.JobWorkstream{ID: id, Name: ws.Name}
	task := factory.JobTaskID(it.ID)
	if hidden, err := h.config.Store.HiddenTaskIDs(id); err == nil && !hidden[task] {
		out.Task = task
	}
	return out
}
