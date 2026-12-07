package serve

import (
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// projectAgentPause reads (GET) or sets (PUT {paused}, If-Match: rev) the
// durable pause on a project's agent. Reading needs view; only the person
// who looks after the project, never an agent, pauses or resumes it.
func (h *Handler) projectAgentPause(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPut {
		if viewer.Agent != nil || !viewer.canWrite(ws) || !viewer.stewards(ws) {
			h.fail(w, http.StatusForbidden, "only the person who looks after this project pauses or resumes its agent")
			return
		}
		rev, ok := h.ifMatch(w, r)
		if !ok {
			return
		}
		var body struct {
			Paused *bool `json:"paused"`
		}
		if !h.decode(w, r, &body, false) {
			return
		}
		if body.Paused == nil {
			h.fail(w, http.StatusUnprocessableEntity, "paused says whether the agent is paused")
			return
		}
		pause := (*factory.AgentPause)(nil)
		if *body.Paused {
			pause = &factory.AgentPause{By: factory.PersonRef{ID: viewer.Handle, Name: h.personNames()(viewer.Handle)}, At: h.clock().UTC().Format(time.RFC3339Nano)}
		}
		before, saved, err := h.editPart(ws.ID, viewer, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
			if cur.Rev != rev {
				return false, errWorkstreamStale
			}
			if (cur.AgentPause != nil) == *body.Paused {
				return false, nil
			}
			cur.AgentPause = pause
			return true, nil
		})
		if h.workstreamRefused(w, err) {
			return
		}
		ws = saved
		if before.Rev != saved.Rev {
			verb := "resumed project agent"
			if *body.Paused {
				verb = "paused project agent"
			}
			h.recordWorkstream(r, saved.ID, verb, "")
			h.publishWorkstreamPart(saved, api.PartWorkstream, "", h.orgActor(r), saved.Rev, false)
		}
	}
	h.write(w, http.StatusOK, api.ProjectAgentPause{Rev: ws.Rev, Paused: ws.AgentPause != nil, Pause: ws.AgentPause})
}
