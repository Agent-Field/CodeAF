package main

// ── codeaf app: HOW AN ORGANIZATION READS GITHUB ────────────────────────────
//
// The engine's half of appwire.FactoryGitHubStatusReader: one GET of the
// factory's /v1/github as the signed-in caller, answered as it came, with the
// connection it is about. A read; nothing is retried here.

import (
	"context"
	"errors"
	"github.com/Agent-Field/codeaf/internal/config"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

var _ appwire.FactoryGitHubStatusReader = (*appBackend)(nil)

const appFactoryGitHubRoute = "/v1/github"

func (b *appBackend) FactoryGitHubStatus(ctx context.Context, id string) (appwire.FactoryGitHubStatus, error) {
	var read struct {
		CanChangeReader  bool                      `json:"can_change_reader,omitempty"`
		ServerPublishing string                    `json:"server_publishing,omitempty"`
		Login            string                    `json:"login"`
		Via              string                    `json:"via"`
		PollingEvery     string                    `json:"polling_every"`
		GrantedBy        string                    `json:"granted_by"`
		GrantedAt        *time.Time                `json:"granted_at"`
		App              *appwire.FactoryGitHubApp `json:"app"`
	}
	if err := b.factoryHub().read(ctx, id, appFactoryGitHubRoute, appFactorySmall, &read); err != nil {
		return appwire.FactoryGitHubStatus{}, err
	}
	out := appwire.FactoryGitHubStatus{Factory: id, Login: read.Login, Via: read.Via, PollingEvery: read.PollingEvery, GrantedBy: read.GrantedBy, App: read.App,
		CanChangeReader: read.CanChangeReader, ServerPublishing: read.ServerPublishing}
	if read.GrantedAt != nil {
		out.GrantedAt = read.GrantedAt.UTC().Format(time.RFC3339)
	}
	return out, nil
}

// PublishingAccount checks only this profile, exactly as factoryPublisherWith
// does before a push. No token or GitHub error body leaves this process.
func (b *appBackend) PublishingAccount(ctx context.Context, id string) (appwire.PublishingAccount, error) {
	h := b.factoryHub()
	_, credential, err := h.credentialed(ctx, id)
	if err != nil {
		return appwire.PublishingAccount{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	token, _ := factorygithub.TokenAt(ctx, config.ProfileDir())
	status := publishingAccount(ctx, token, forge.NewClient(token).Me)
	return status, h.staleCredential(id, credential)
}
func publishingAccount(ctx context.Context, token string, me func(context.Context) (string, error)) appwire.PublishingAccount {
	if token == "" {
		return appwire.PublishingAccount{State: "missing"}
	}
	login, err := me(ctx)
	var status *forge.APIError
	switch {
	case err == nil && login != "":
		return appwire.PublishingAccount{State: "verified", Login: login}
	case err == nil:
		return appwire.PublishingAccount{State: "denied"}
	case errors.As(err, &status) && !status.IsRateLimited():
		switch status.StatusCode {
		case http.StatusUnauthorized:
			return appwire.PublishingAccount{State: "expired"}
		case http.StatusForbidden, http.StatusNotFound:
			return appwire.PublishingAccount{State: "denied"}
		}
	}
	return appwire.PublishingAccount{State: "unavailable"}
}
