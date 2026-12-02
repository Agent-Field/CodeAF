package serve_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A REPOSITORY SAYS WHO KEEPS IT: the operator who turned it on, and when. A
// repository turned on before the factory kept that says nobody.
func TestTheRepoSaysWhoKeepsIt(t *testing.T) {
	f := newOffFloor(t, "acme/web")
	f.create(t, factory.Item{Repo: "acme/web", Num: 5, State: factory.StateNew, Assignee: "sam"})
	f.create(t, factory.Item{Repo: "acme/api", Num: 6, State: factory.StateNew, Assignee: "sam"})
	checkJSON(t, verbRequest(f.h, "PUT", "/v1/repos/acme/api", `{"on": true}`), 200)
	q := queueJobs(t, f, "")
	keepers := map[string]*factory.RepoKeep{}
	for _, r := range q.Repos {
		keepers[strings.ToLower(r.Name)] = r.Keeper
	}
	if k := keepers["acme/api"]; k == nil || k.By != "sam" || !k.At.Equal(now) {
		t.Fatalf("acme/api keeper = %+v, want sam at %s (repos %+v)", k, now, q.Repos)
	}
	if k, listed := keepers["acme/web"]; !listed || k != nil {
		t.Fatalf("acme/web keeper = %+v (listed %v), want none for a repo turned on before keepers were kept", k, listed)
	}
}
