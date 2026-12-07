package serve

import (
	"net/http"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// ── WHAT THE ORGANIZATION'S AGENTS RUN ON AND REACH, FOR EVERY MEMBER ──────
//
// GET /v1/org/scope answers any signed-in person ([api.OrgScope]): the model
// the server's agents answer on, where they run, whether the organization's
// key pays, what they can reach and whether this server keeps a person's own
// keys. It is deliberately narrower than the operator's reads: no key, no
// key's tail, no name of who set one (GET /v1/org/keys), no runner list
// (GET /v1/org/readiness), and the login the server reaches GitHub as only
// when the operator asks. A bot is not admitted (botRoutes does not list it).

func (h *Handler) orgScopeRoutes() {
	h.route("/v1/org/scope", map[string]http.HandlerFunc{http.MethodGet: h.orgScope})
}

func (h *Handler) orgScope(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	if _, ok := h.hostedPerson(w, r); !ok {
		return
	}
	operator := h.isOperator(r)
	out := api.OrgScope{
		Operator: operator,
		Model:    api.OrgScopeModel{Runner: h.agentRunner(), Provider: modelsource.DefaultID, Payer: api.OrgScopePayerNone},
		PersonalKeys: api.OrgScopeKeys{
			Served:    h.personalKeysServed(),
			Providers: append([]string(nil), store.PersonKeyProviders...),
		},
	}
	// The organization's own default, read the way a turn reads it with no
	// conversation of its own yet: the store's default model first, then the
	// server's, never a person's.
	if h.config.WorkstreamAgent != nil && h.config.WorkstreamAgentModel != nil {
		out.Model.Model, out.Model.Effort = roles.SplitEffort(h.config.WorkstreamAgentModel(filepath.Join(h.config.Store.Root(), agentDirName)))
	}
	if h.orgModelKey() != "" {
		out.Model.Payer = api.OrgScopePayerOrg
	}
	repos, err := h.config.Store.Repos()
	if h.failed(w, err) {
		return
	}
	out.Reach.Repositories = len(repos)
	if h.seam.GitHub != nil {
		link, err := h.seam.GitHub(r.Context())
		gh := api.OrgGitHub{Connected: err == nil && link.Connected()}
		if gh.Connected && operator {
			gh.Login, gh.Via = link.Login, link.Via
		}
		out.Reach.GitHub = &gh
	}
	if hc := h.config.Hosted; hc != nil && hc.state != nil {
		out.Reach.GitHosts = hostedGitOrigins(hc)
	}
	h.write(w, http.StatusOK, out)
}

// personalKeysServed says a person may keep their own key here: the
// /v1/hosted/keys routes are mounted and the sealed store can keep one.
func (h *Handler) personalKeysServed() bool {
	hc := h.config.Hosted
	if hc == nil || hc.state == nil {
		return false
	}
	hs := hc.state
	return hs.keys != nil && !hs.keys.Locked() && hs.keysErr == nil
}
