package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// orgReadiness answers GET /v1/org/readiness for the operator: the
// organization's GitHub link, the providers it keeps a model key for, where
// its agents run and its enrolled runners ([api.OrgReadiness]). It is the
// operator's because it names every runner and the server's own GitHub
// identity, which /v1/setup/readiness scopes to a caller's own machines.
func (h *Handler) orgReadiness(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) || !h.requireOperator(w, r) {
		return
	}
	keys, err := h.config.Store.OrgKeys()
	if h.failed(w, err) {
		return
	}
	out := api.OrgReadiness{KeyProviders: make([]string, 0, len(keys)), AgentRunner: h.agentRunner()}
	for _, k := range keys {
		out.KeyProviders = append(out.KeyProviders, k.Provider)
	}
	if h.seam.GitHub != nil {
		link, err := h.seam.GitHub(r.Context())
		gh := api.OrgGitHub{Connected: err == nil && link.Connected()}
		if gh.Connected {
			gh.Login, gh.Via = link.Login, link.Via
		}
		out.GitHub = &gh
	}
	if h.workers != nil {
		out.Runners = h.orgRunners()
	}
	h.write(w, http.StatusOK, out)
}

// orgRunners is every enrolled computer, by machine, and of those the ones
// online now ([Handler.readinessRunnerCounts] with no owner: all of them).
func (h *Handler) orgRunners() *api.OrgRunners {
	online, need := h.readinessRunnerCounts(nil)
	machines := map[string]bool{}
	h.workers.mu.RLock()
	for _, row := range h.workers.credentials {
		machines[row.Worker.Machine] = true
	}
	h.workers.mu.RUnlock()
	return &api.OrgRunners{Enrolled: len(machines), Online: online, NeedProvider: need}
}
