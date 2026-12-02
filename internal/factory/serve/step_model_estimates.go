package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// stepModelEstimates answers GET /v1/repos/{owner}/{repo}/step-estimates?step=S:
// per answering model, the median of what one finished try of step S cost in
// a repository the caller can see, read ONLY from the jobs the caller can see
// (forViewer), so no spend of a job hidden from them shapes the answer.
func (h *Handler) stepModelEstimates(w http.ResponseWriter, r *http.Request) {
	owner, name, ok := h.splitRepo(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	step := strings.TrimSpace(query.Get("step"))
	if len(query) != 1 || len(query["step"]) != 1 || step == "" || len(step) > 200 {
		h.fail(w, http.StatusUnprocessableEntity, "the estimate takes step, once")
		return
	}
	if !h.require(w, h.seam.Load != nil) {
		return
	}
	s, err := h.seam.Load()
	if h.failed(w, err) {
		return
	}
	s, _, _ = h.forViewer(r, s)
	if h.authFailed(w, r) {
		return
	}
	repo := owner + "/" + name
	h.write(w, http.StatusOK, api.StepModelEstimates{Factory: h.factory, Repo: repo, Step: step,
		Models: api.FromStepModelEstimates(factory.StepModelEstimates(s.Items, repo, step))})
}
