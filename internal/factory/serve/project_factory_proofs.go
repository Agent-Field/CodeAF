package serve

import (
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const projectProofRecipientMost = 100

// projectProofRecipients checks project visibility before accepting a route.
// Delivery checks repository and project access again on the recipient's
// own request.
func (h *Handler) projectProofRecipients(r *http.Request, ws factory.OrgWorkstream, handles []string) ([]string, error) {
	if len(handles) > projectProofRecipientMost {
		return nil, invalidf("a project may route proofs to at most %d people", projectProofRecipientMost)
	}
	accepted := make([]string, 0, len(handles))
	seen := map[string]bool{}
	operator := factory.NormalizeHandle(h.operatorLogin(r))
	for _, handle := range handles {
		person := factory.NormalizeHandle(handle)
		target := h.viewerOf(person)
		target.Operator = person != "" && person == operator
		if person == "" || len(person) > 80 || seen[person] || !target.canSee(ws) {
			return nil, invalidf("proof recipients must be distinct people who can see this project")
		}
		accepted = append(accepted, person)
		seen[person] = true
	}
	return accepted, nil
}

func (h *Handler) projectFactoryProofs(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.findWorkstream(w, r)
	if !ok || h.spaceRefused(w, ws) {
		return
	}
	if viewer.Agent != nil || !viewer.Member || !slices.Contains(ws.FactoryProofRecipients, viewer.Handle) {
		h.fail(w, http.StatusForbidden, "this project does not route Factory proofs to you")
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) || h.authFailed(w, r) {
		return
	}
	proofs := make([]api.ProjectFactoryProof, 0, len(jobs))
	for _, item := range jobs {
		if !factory.IsIssueJob(item) || len(item.Proof) == 0 {
			continue
		}
		job := api.FromItem(item)
		proofs = append(proofs, api.ProjectFactoryProof{Job: job.ID, Title: job.Title, Claims: job.Claims})
	}
	slices.SortFunc(proofs, func(a, b api.ProjectFactoryProof) int { return b.Job - a.Job })
	h.write(w, http.StatusOK, api.ProjectFactoryProofs{Proofs: proofs})
}
