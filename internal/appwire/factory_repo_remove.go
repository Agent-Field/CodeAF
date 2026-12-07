package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── REMOVING ONE REPOSITORY FROM THE FACTORY ───────────────────────────────
//
// factory.repo_remove removes one connected repository from the factory, on
// the factory's own route DELETE /v1/repos/{owner}/{repo}. The factory refuses
// anyone but its operator (403), the same door as turning a repository off,
// and refuses while any job of the repository is running, queued or waiting
// on a person (409 has_running, in the factory's words): a removal never
// stops work. Once removed, the repository leaves the watched list and the
// settings the factory kept for it are forgotten; its finished jobs stay on
// the queue as history. GitHub's link, tokens and app installation are not
// touched. The write is sent once.

// FeatureFactoryRepoRemove is announced in hello when the engine serves
// factory.repo_remove.
const FeatureFactoryRepoRemove = "factory.repo_remove"

// FactoryRepoRemoveParams names one repository (owner/name).
type FactoryRepoRemoveParams struct {
	OrgConn
	Repo string `json:"repo"`
}

func withFactoryRepoRemoveFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureFactoryRepoRemove)
	}
	return hello
}

func init() {
	const name = "factory.repo_remove"
	methods[name] = orgMethod[FactoryRepoRemoveParams, api.RepoRemoved](name, func(p FactoryRepoRemoveParams) (OrgRequest, error) {
		owner, repo, ok := strings.Cut(strings.TrimSpace(p.Repo), "/")
		if !ok || !repoOwnerPattern.MatchString(owner) || !repoNamePattern.MatchString(repo) ||
			owner == "." || owner == ".." || repo == "." || repo == ".." {
			return OrgRequest{}, Errorf(CodeBadParams, "repo must be owner/name")
		}
		return OrgRequest{Method: http.MethodDelete, Path: "/v1/repos/" + owner + "/" + repo}, nil
	})
}
