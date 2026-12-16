package appwire

import (
	"context"
	"net/http"
)

// ── HOW AN ORGANIZATION READS GITHUB ────────────────────────────────────────
//
// factory.github_status is one read of a factory's GET /v1/github for the
// signed-in caller: the organization's own GitHub identity and, when its server
// reads GitHub through a GitHub App, that App's installation (the account it is
// installed on, all or chosen repositories, where an owner changes that, and
// what is wrong while GitHub refuses it). Sources draws it for a hosted
// organization instead of this machine's own GitHub connection, which such a
// server never uses. `app` is absent for a server without an App and from an
// older server: that is no App, never an error. Nothing here writes or retries.

// FeatureFactoryGitHubStatus is announced in hello when the engine serves
// factory.github_status.
const FeatureFactoryGitHubStatus = "factory.github_status"

// FactoryGitHubApp is the organization's GitHub App as its server says it.
type FactoryGitHubApp struct {
	Name        string `json:"name"`
	Account     string `json:"account"`
	AccountType string `json:"account_type,omitempty"`
	// Selection is GitHub's word: "all" or "selected".
	Selection string `json:"selection"`
	ManageURL string `json:"manage_url,omitempty"`
	// Problem is present only while GitHub refuses the App.
	Problem string `json:"problem,omitempty"`
}

// FactoryGitHubStatus is factory.github_status's answer.
type FactoryGitHubStatus struct {
	CanChangeReader  bool              `json:"can_change_reader,omitempty"`
	ServerPublishing string            `json:"server_publishing,omitempty"`
	Factory          string            `json:"factory"`
	Login            string            `json:"login,omitempty"`
	Via              string            `json:"via,omitempty"`
	PollingEvery     string            `json:"polling_every,omitempty"`
	GrantedBy        string            `json:"granted_by,omitempty"`
	GrantedAt        string            `json:"granted_at,omitempty"`
	App              *FactoryGitHubApp `json:"app,omitempty"`
}

// FactoryGitHubStatusReader is the engine's half of factory.github_status.
type FactoryGitHubStatusReader interface {
	FactoryGitHubStatus(ctx context.Context, id string) (FactoryGitHubStatus, error)
}

func withFactoryGitHubStatusFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryGitHubStatusReader); ok {
		hello = withFeature(hello, FeatureFactoryGitHubStatus)
		if _, ok := e.(publishingAccountReader); ok {
			hello = withFeature(hello, "factory.github_accounts")
		}
	}
	return hello
}

func init() {
	methods["factory.github_status"] = typed(func(e Engine, p FactoryRef) (*FactoryGitHubStatus, error) {
		r, ok := e.(FactoryGitHubStatusReader)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve factory.github_status")
		}
		id, err := factoryID(p.Factory)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := r.FactoryGitHubStatus(ctx, id)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

type PublishingAccount struct {
	State string `json:"state"`
	Login string `json:"login,omitempty"`
}
type publishingAccountReader interface {
	PublishingAccount(context.Context, string) (PublishingAccount, error)
}
type githubReaderParams struct {
	OrgConn
	Enabled *bool `json:"enabled"`
}

func init() {
	methods["factory.github_reader"] = orgMethod[githubReaderParams, Empty]("factory.github_reader", func(p githubReaderParams) (OrgRequest, error) {
		if p.Enabled == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "enabled is required")
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/github/reader", Body: map[string]bool{"enabled": *p.Enabled}}, nil
	})
	methods["factory.publishing_account"] = typed(func(e Engine, p OrgConn) (*PublishingAccount, error) {
		f, ok := e.(publishingAccountReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot check the publishing account")
		}
		id, err := factoryID(p.Connection)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		status, err := f.PublishingAccount(ctx, id)
		return &status, err
	})
}
