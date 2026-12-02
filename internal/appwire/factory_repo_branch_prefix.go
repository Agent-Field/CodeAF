package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ONE REPOSITORY'S JOB BRANCH PREFIX ─────────────────────────────────────
//
// factory.repo_branch_prefix_set sets how every new job branch on one
// repository starts ("fx/" instead of the person's handle or factory/), on the
// factory's own route PUT /v1/repos/{owner}/{repo}/branch-prefix. The factory
// keeps it and refuses anyone but its operator (403). factory.queue's repos
// carry it back as branch_prefix. A job that already has a branch keeps it.
//
// The prefix is checked here the way the factory checks it
// ([factory.RepoBranchPrefix]): one lower-case segment, sent with its slash.
// "" takes the repository back to the default; an absent prefix is refused
// rather than read as "". The write is sent once.

// FeatureFactoryRepoBranchPrefix is announced in hello when the engine serves
// factory.repo_branch_prefix_set and reads factory.queue's repos[].branch_prefix.
const FeatureFactoryRepoBranchPrefix = "factory.repo_branch_prefix"

// FactoryRepoBranchPrefixParams names one repository (owner/name) and its
// prefix; Prefix is required, "" for the default.
type FactoryRepoBranchPrefixParams struct {
	OrgConn
	Repo   string  `json:"repo"`
	Prefix *string `json:"prefix"`
}

func withFactoryRepoBranchPrefixFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureFactoryRepoBranchPrefix)
	}
	return hello
}

func init() {
	const name = "factory.repo_branch_prefix_set"
	methods[name] = orgMethod[FactoryRepoBranchPrefixParams, api.RepoBranchPrefixSet](name, func(p FactoryRepoBranchPrefixParams) (OrgRequest, error) {
		owner, repo, ok := strings.Cut(strings.TrimSpace(p.Repo), "/")
		if !ok || !repoOwnerPattern.MatchString(owner) || !repoNamePattern.MatchString(repo) ||
			owner == "." || owner == ".." || repo == "." || repo == ".." {
			return OrgRequest{}, Errorf(CodeBadParams, "repo must be owner/name")
		}
		if p.Prefix == nil {
			return OrgRequest{}, Errorf(CodeBadParams, `prefix must be a branch prefix, or "" for the default`)
		}
		prefix, err := factory.RepoBranchPrefix(*p.Prefix)
		if err != nil {
			return OrgRequest{}, Errorf(CodeBadParams, "%s", err.Error())
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/repos/" + owner + "/" + repo + "/branch-prefix",
			Body: map[string]string{"prefix": prefix}}, nil
	})
}
