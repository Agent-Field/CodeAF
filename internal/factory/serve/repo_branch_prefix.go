package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// setRepoBranchPrefix is PUT /v1/repos/{owner}/{repo}/branch-prefix {prefix}:
// the start of every new job branch on one repository, the operator's only
// ([factory.RepoBranchPrefix]); "" takes it back to the default. A job that
// already has a branch keeps it.
func (h *Handler) setRepoBranchPrefix(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) || !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	repo := r.PathValue("owner") + "/" + r.PathValue("repo")
	if !store.RepoName(repo) {
		h.fail(w, http.StatusUnprocessableEntity, "repo must be owner/name")
		return
	}
	if !h.repoVisible(r, repo) {
		h.fail(w, http.StatusNotFound, "repository not found")
		return
	}
	var body api.RepoBranchPrefix
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Prefix == nil {
		h.fail(w, http.StatusUnprocessableEntity, `prefix must be a branch prefix, or "" for the default`)
		return
	}
	prefix, err := factory.RepoBranchPrefix(*body.Prefix)
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if h.failed(w, h.config.Store.SetRepoBranchPrefix(repo, prefix, h.operatorLogin(r), h.clock())) {
		return
	}
	detail := "new job branches on " + repo + " start " + prefix
	if prefix == "" {
		detail = "new job branches on " + repo + " use the default prefix"
	}
	if h.failed(w, h.operatorEvent(r, record.ReposChanged, "repo:"+repo, detail)) {
		return
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.RepoBranchPrefixSet
	}{h.factory, api.RepoBranchPrefixSet{Repo: repo, Prefix: prefix}})
}

// repoBranchPrefixes says on each queue repository how its new job branches
// start, where the operator set that.
func (h *Handler) repoBranchPrefixes(repos []api.Repo) {
	st := h.config.Store
	if st == nil || len(repos) == 0 {
		return
	}
	prefixes, err := st.RepoBranchPrefixes()
	if err != nil || len(prefixes) == 0 {
		return
	}
	for i := range repos {
		repos[i].BranchPrefix = prefixes[strings.ToLower(repos[i].Name)]
	}
}
