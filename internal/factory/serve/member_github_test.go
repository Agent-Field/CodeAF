package serve

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A MEMBER'S JOB READS GITHUB AS THAT MEMBER on the organization's server:
// the read a create makes of the repository's pipeline carries the member's
// own GitHub access, never the server's, and a member with none is told in
// plain words what to add, as the github_access ask.
func memberPipelineScene(t *testing.T) (*orgRepoScene, *[]string) {
	t.Helper()
	sc := newOrgRepoScene(t, func(s *factory.Seam, _ *store.Store) {
		s.RecipeAt = func(string) (factory.Recipe, []factory.Problem, string, error) {
			return factory.DefaultRecipe(), nil, "", nil
		}
	})
	sc.turnOn(t, "acme/api")
	var mu sync.Mutex
	seen := &[]string{}
	sc.h.config.Pipeline = func(ctx context.Context, repo, _ string) (pipeline.File, error) {
		token, member, err := factorygithub.Member(ctx)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case !member:
			*seen = append(*seen, "server")
		case err != nil:
			return pipeline.File{}, err
		case token == "":
			return pipeline.File{}, factory.NeedsGitHubAccess{Repo: repo}
		default:
			*seen = append(*seen, token)
		}
		return pipeline.Defaults(), nil
	}
	return sc, seen
}

func TestAMembersPipelineReadCarriesTheirOwnGitHubAccess(t *testing.T) {
	sc, seen := memberPipelineScene(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir"})
	w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "Retry webhook deliveries", Source: factory.AskApp, Workstream: sc.ws.ID, Pipeline: "issue"}, "")
	if w.Code != 201 {
		t.Fatalf("abir's job = %d %s", w.Code, w.Body)
	}
	if len(*seen) == 0 || (*seen)[0] != "gh-abir" {
		t.Fatalf("the create read GitHub as %q; want abir's own access", *seen)
	}
}

func TestAMemberWithNoGitHubAccessIsToldWhatToAdd(t *testing.T) {
	sc, seen := memberPipelineScene(t)
	memberGitHub(t, map[string]string{})
	w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "Retry webhook deliveries", Source: factory.AskApp, Workstream: sc.ws.ID, Pipeline: "issue"}, "")
	body := w.Body.String()
	if w.Code != 409 || !strings.Contains(body, "Add your GitHub access to start jobs on acme/api") || !strings.Contains(body, `"reason":"`+api.ReasonGitHubAccess+`"`) {
		t.Fatalf("abir with no GitHub access = %d %s", w.Code, body)
	}
	if strings.Contains(body, "not connected") || len(*seen) != 0 {
		t.Fatalf("the create fell back to the server's connection: %s, reads %q", body, *seen)
	}
}
