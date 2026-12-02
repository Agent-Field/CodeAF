package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE OPERATOR MAY MAKE A RUNNER OF THEIRS THE ORGANIZATION'S. The roster
// then names the organization as its owner ("Build runners owned by Acme")
// while still saying who enrolled it, and the runner stays the
// organization's when its worker attaches again. Nobody else may, and a
// person's own runner stays theirs. Which jobs it takes does not change.
// The write is PUT /v1/org/runners/{runner}.
func TestAnOperatorMakesARunnerTheOrganizations(t *testing.T) {
	o := newWSOrg(t)
	o.do(t, "owner", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "build-02", Machine: "build-02"}, 201, nil)
	o.do(t, "owner", "PUT", "/v1/org/runners/build-02", -1, api.RunnerOrg{Org: true}, 200, nil)
	runner := func(who, id string) api.Runner {
		var list api.Runners
		o.do(t, who, "GET", "/v1/runners", -1, nil, 200, &list)
		for _, r := range list.Runners {
			if r.ID == id {
				if r.OrgOwned && r.OrgName != list.Factory.Name {
					t.Fatalf("org name %q, factory %q", r.OrgName, list.Factory.Name)
				}
				return r
			}
		}
		t.Fatalf("%s does not see %s", who, id)
		return api.Runner{}
	}
	if got := runner("owner", "build-02"); !got.OrgOwned || got.Owner != "owner" {
		t.Fatalf("the organization's runner reads %+v", got)
	}
	o.do(t, "owner", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "build-02", Machine: "build-02"}, 201, nil)
	if got := runner("owner", "build-02"); !got.OrgOwned {
		t.Fatalf("attaching again made it personal: %+v", got)
	}

	o.do(t, "abir", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "laptop", Machine: "laptop"}, 201, nil)
	o.do(t, "abir", "PUT", "/v1/org/runners/laptop", -1, api.RunnerOrg{Org: true}, 403, nil)
	if got := runner("abir", "laptop"); got.OrgOwned || got.OrgName != "" {
		t.Fatalf("a person's own runner reads as the organization's: %+v", got)
	}
	// A capacity change leaves it as it was; the operator may make it
	// personal again.
	o.do(t, "owner", "PUT", "/v1/runners/build-02", -1, api.RunnerSettings{Slots: 3}, 200, nil)
	if got := runner("owner", "build-02"); !got.OrgOwned {
		t.Fatalf("a capacity change made it personal: %+v", got)
	}
	o.do(t, "owner", "PUT", "/v1/org/runners/build-02", -1, api.RunnerOrg{Org: false}, 200, nil)
	if got := runner("owner", "build-02"); got.OrgOwned || got.OrgName != "" {
		t.Fatalf("made personal, it reads %+v", got)
	}
	o.do(t, "owner", "PUT", "/v1/org/runners/nowhere", -1, api.RunnerOrg{Org: true}, 404, nil)
}
