package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// keepRepos records the operator who turned repos on as their keeper. A
// keeper that cannot be written leaves the switch as it is: it is a fact
// about the switch, never a condition of it.
func (h *Handler) keepRepos(r *http.Request, repos []string) {
	st := h.config.Store
	if st == nil || len(repos) == 0 {
		return
	}
	who, err := h.callerHandle(r)
	if err != nil || who == "" {
		return
	}
	_ = st.KeepRepos(repos, who, h.clock())
}

// repoKeepers says on each queue repository who keeps it, where the factory
// kept that ([factory.RepoKeep]).
func (h *Handler) repoKeepers(repos []api.Repo) {
	st := h.config.Store
	if st == nil || len(repos) == 0 {
		return
	}
	keepers, err := st.RepoKeepers()
	if err != nil || len(keepers) == 0 {
		return
	}
	for i := range repos {
		if k, ok := keepers[strings.ToLower(repos[i].Name)]; ok {
			k := k
			repos[i].Keeper = &k
		}
	}
}

// added is the repositories next turns on that were off in before.
func added(before, next []string) []string {
	was := make(map[string]bool, len(before))
	for _, name := range before {
		was[strings.ToLower(name)] = true
	}
	var out []string
	for _, name := range next {
		if !was[strings.ToLower(name)] {
			out = append(out, name)
		}
	}
	return out
}
