package serve_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A REPOSITORY SAYS HOW ITS NEW JOB BRANCHES START. The operator sets the
// prefix (PUT /v1/repos/{owner}/{repo}/branch-prefix), the queue's repository
// carries it, a prefix a restarted worker could not find again is refused,
// and "" takes it back to the default, which the queue leaves absent.
func TestTheRepoSaysHowItsJobBranchesStart(t *testing.T) {
	f := newOffFloor(t, "acme/web", "acme/api")
	f.create(t, factory.Item{Repo: "acme/web", Num: 5, State: factory.StateNew, Assignee: "sam"})
	f.create(t, factory.Item{Repo: "acme/api", Num: 6, State: factory.StateNew, Assignee: "sam"})
	prefixes := func() map[string]string {
		out := map[string]string{}
		for _, r := range queueJobs(t, f, "").Repos {
			out[strings.ToLower(r.Name)] = r.BranchPrefix
		}
		return out
	}

	setPrefix := func(body, want string) {
		t.Helper()
		w := verbRequest(f.h, "PUT", "/v1/repos/acme/web/branch-prefix", body)
		var got api.RepoBranchPrefixSet
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Repo != "acme/web" || got.Prefix != want {
			t.Fatalf("setting prefix %q returned %d %s", want, w.Code, w.Body)
		}
	}
	setPrefix(`{"prefix":"FX"}`, "fx/")
	if got := prefixes(); got["acme/web"] != "fx/" || got["acme/api"] != "" {
		t.Fatalf("queue prefixes %v", got)
	}

	checkJSON(t, verbRequest(f.h, "PUT", "/v1/repos/acme/web/branch-prefix", `{"prefix":"a/b"}`), 422)
	checkJSON(t, verbRequest(f.h, "PUT", "/v1/repos/acme/web/branch-prefix", `{}`), 422)
	if got := prefixes(); got["acme/web"] != "fx/" {
		t.Fatalf("a refused prefix changed it: %v", got)
	}

	setPrefix(`{"prefix":""}`, "")
	if got := prefixes(); got["acme/web"] != "" {
		t.Fatalf("cleared prefix still %q", got["acme/web"])
	}
}
