package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AN ORGANIZATION'S READINESS IS READ BEFORE A FACTORY IS ATTACHED (Design 2
// F13): the operator reads, in one answer, who the server reaches GitHub as,
// the providers the organization keeps a model key for, where its agents run
// and how many runners are enrolled. Nobody else reads it.
func TestOrgReadinessIsTheOperatorsOneRead(t *testing.T) {
	o := newWSOrg(t, func(s *factory.Seam) {
		s.GitHub = func(context.Context) (factory.GitHubLink, error) {
			return factory.GitHubLink{Login: "acme-factory[bot]", Via: factory.ViaToken}, nil
		}
	})
	var before api.OrgReadiness
	o.do(t, "owner", "GET", "/v1/org/readiness", -1, nil, 200, &before)
	if before.GitHub == nil || !before.GitHub.Connected || before.GitHub.Login != "acme-factory[bot]" {
		t.Fatalf("github = %+v, want connected as acme-factory[bot]", before.GitHub)
	}
	if len(before.KeyProviders) != 0 || before.Runners == nil || before.Runners.Enrolled != 0 || before.AgentRunner == "" {
		t.Fatalf("before a key or a runner: %+v", before)
	}
	o.do(t, "owner", "PUT", "/v1/org/keys/openrouter", -1, api.OrgKeyPut{Key: testOrgKey}, 200, nil)
	var after api.OrgReadiness
	o.do(t, "owner", "GET", "/v1/org/readiness", -1, nil, 200, &after)
	if len(after.KeyProviders) != 1 || after.KeyProviders[0] != "openrouter" {
		t.Fatalf("key providers = %v, want openrouter", after.KeyProviders)
	}
	o.do(t, "abir", "GET", "/v1/org/readiness", -1, nil, 403, nil)
}
