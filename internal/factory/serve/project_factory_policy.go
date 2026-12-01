package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (h *Handler) projectFactoryPolicy(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.findWorkstream(w, r)
	if !ok || h.spaceRefused(w, ws) {
		return
	}
	if r.Method == http.MethodPut {
		if viewer.Agent != nil || !viewer.canWrite(ws) {
			h.fail(w, http.StatusForbidden, errWorkstreamNoWrite.Error())
			return
		}
		rev, ok := h.ifMatch(w, r)
		if !ok {
			return
		}
		var body api.ProjectFactoryPolicyPut
		if !h.decode(w, r, &body, false) {
			return
		}
		if body.MergePolicy != api.ProjectMergeInherit && body.MergePolicy != api.ProjectMergeManualOnly {
			h.fail(w, http.StatusUnprocessableEntity, "merge_policy must be inherit or manual_only")
			return
		}
		if !h.saveProjectFactoryPolicy(w, r, &ws, viewer, rev, body) {
			return
		}
	}
	policy := api.ProjectMergeInherit
	if ws.ManualMergeOnly {
		policy = api.ProjectMergeManualOnly
	}
	h.write(w, http.StatusOK, api.ProjectFactoryPolicy{
		Rev: ws.Rev, MergePolicy: policy,
		AllowedMergePolicies: []string{api.ProjectMergeInherit, api.ProjectMergeManualOnly},
	})
}

func (h *Handler) saveProjectFactoryPolicy(w http.ResponseWriter, r *http.Request, ws *factory.OrgWorkstream, viewer wsViewer, rev int, body api.ProjectFactoryPolicyPut) bool {
	// Auto-merge takes the same lock before reading and sending a merge.
	unlock, err := h.lockConsent()
	if h.failed(w, err) {
		return false
	}
	defer unlock()
	_, saved, err := h.editPart(ws.ID, viewer, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
		if cur.Rev != rev {
			return false, errWorkstreamStale
		}
		cur.ManualMergeOnly = body.MergePolicy == api.ProjectMergeManualOnly
		return true, nil
	})
	if h.workstreamRefused(w, err) {
		return false
	}
	*ws = saved
	h.recordWorkstream(r, ws.ID, "set Factory merge policy", body.MergePolicy)
	h.publishWorkstreamPart(*ws, api.PartWorkstream, "", h.orgActor(r), ws.Rev, false)
	return true
}

func (h *Handler) projectManualMergeOnly(job int) (bool, error) {
	st := h.config.Store
	id, found, err := st.WorkstreamOfJob(job)
	if err != nil || !found {
		return false, err
	}
	ws, _, err := st.Workstream(id)
	return ws.ManualMergeOnly, err
}
