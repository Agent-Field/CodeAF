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
		if err := body.Validate(); err != nil {
			h.fail(w, http.StatusUnprocessableEntity, err.Error())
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
		ProofRecipients:      append([]string{}, ws.FactoryProofRecipients...),
	})
}

func (h *Handler) saveProjectFactoryPolicy(w http.ResponseWriter, r *http.Request, ws *factory.OrgWorkstream, viewer wsViewer, rev int, body api.ProjectFactoryPolicyPut) bool {
	if body.ProofRecipients != nil {
		recipients, err := h.projectProofRecipients(r, *ws, *body.ProofRecipients)
		if h.workstreamRefused(w, err) {
			return false
		}
		body.ProofRecipients = &recipients
	}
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
		if body.MergePolicy != "" {
			cur.ManualMergeOnly = body.MergePolicy == api.ProjectMergeManualOnly
		}
		if body.ProofRecipients != nil {
			cur.FactoryProofRecipients = *body.ProofRecipients
		}
		return true, nil
	})
	if h.workstreamRefused(w, err) {
		return false
	}
	*ws = saved
	if body.MergePolicy != "" {
		h.recordWorkstream(r, ws.ID, "set Factory merge policy", body.MergePolicy)
	}
	if body.ProofRecipients != nil {
		h.recordWorkstream(r, ws.ID, "set Factory proof recipients", "")
	}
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
