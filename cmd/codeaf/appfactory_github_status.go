package main

// ── codeaf app: HOW AN ORGANIZATION READS GITHUB ────────────────────────────
//
// The engine's half of appwire.FactoryGitHubStatusReader: one GET of the
// factory's /v1/github as the signed-in caller, answered as it came, with the
// connection it is about. A read; nothing is retried here.

import (
	"context"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

var _ appwire.FactoryGitHubStatusReader = (*appBackend)(nil)

const appFactoryGitHubRoute = "/v1/github"

func (b *appBackend) FactoryGitHubStatus(ctx context.Context, id string) (appwire.FactoryGitHubStatus, error) {
	var read struct {
		Login        string                    `json:"login"`
		Via          string                    `json:"via"`
		PollingEvery string                    `json:"polling_every"`
		GrantedBy    string                    `json:"granted_by"`
		GrantedAt    *time.Time                `json:"granted_at"`
		App          *appwire.FactoryGitHubApp `json:"app"`
	}
	if err := b.factoryHub().read(ctx, id, appFactoryGitHubRoute, appFactorySmall, &read); err != nil {
		return appwire.FactoryGitHubStatus{}, err
	}
	out := appwire.FactoryGitHubStatus{Factory: id, Login: read.Login, Via: read.Via, PollingEvery: read.PollingEvery, GrantedBy: read.GrantedBy, App: read.App}
	if read.GrantedAt != nil {
		out.GrantedAt = read.GrantedAt.UTC().Format(time.RFC3339)
	}
	return out, nil
}
