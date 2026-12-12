package serve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

func (h *Handler) currentGrant(ctx context.Context) (gh.ReadGrant, error) {
	return gh.CurrentGrant(ctx, gh.GrantPath(h.config.TokensPath), h.githubClient(), h.now())
}

func (h *Handler) keepSharedApp(r *http.Request, s accessSession) error {
	if h.mode() != api.FactoryTeam || gh.ServerApp() != nil || s.githubRefresh == "" || s.githubExpires.IsZero() || profileHandle(s) != h.operatorLogin(r) || len(s.profile.Scopes) > 0 {
		return nil
	}
	// No prefix proves the issuer. GitHub must confirm access to the user's
	// installations even when the App has no installations yet.
	var answer struct {
		Installations []struct{} `json:"installations"`
	}
	if err := h.githubJSON(r, http.MethodGet, "https://api.github.com/user/installations", "", s.githubToken, &answer); err != nil || answer.Installations == nil {
		return nil
	}
	grant := gh.ReadGrant{
		Token: s.githubToken, Login: profileHandle(s), GrantedAt: s.created,
		Refresh: s.githubRefresh, Expires: s.githubExpires, RefreshExpires: s.refreshExpires,
		ClientID: s.githubClientID, SessionID: s.id,
	}
	if err := h.keepReadGrant(r, grant); err != nil {
		return err
	}
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if h.dropOldGitHub(true) {
		return h.saveSessions()
	}
	return nil
}

// The caller holds the session lock or is restoring the store at startup.
// Before client IDs were recorded, a refresh token distinguished an expiring
// sign-in from an old all-repositories OAuth sign-in.
func (h *Handler) dropOldGitHub(app bool) bool {
	id := h.config.GitHubClientID
	if id == "" || h.mode() != api.FactoryTeam {
		return false
	}
	changed := false
	for hash, s := range h.sessions.ids {
		if s.githubToken == "" || s.githubClientID == id {
			continue
		}
		if s.githubClientID == "" && (!app || s.githubRefresh != "") {
			continue
		}
		s.githubToken, s.githubRefresh, s.githubExpired = "", "", true
		h.sessions.ids[hash] = s
		h.releaseToken(profileHandle(s))
		changed = true
	}
	return changed
}

func (h *Handler) sharedAppView(ctx context.Context, grant gh.ReadGrant) *githubAppView {
	app := &githubAppView{}
	slug := strings.TrimSpace(env.Value("CODEAF_GITHUB_APP_SLUG"))
	app.Name = strings.TrimSpace(env.Value("CODEAF_GITHUB_APP_NAME"))
	if app.Name == "" {
		app.Name = slug
	}
	if app.Name == "" {
		app.Name = "Agent-Field"
	}
	current, err := h.currentGrant(ctx)
	if errors.Is(err, gh.ErrGrantExpired) {
		app.Problem = "GitHub reading has stopped until " + grant.Login + " signs in again"
		return app
	}
	if err != nil || current.SessionID != grant.SessionID {
		app.Problem = "GitHub is temporarily unavailable"
		return app
	}
	client := h.githubClient()
	installs, err := forge.NewClient(current.Token).WithHTTPClient(&client).UserInstallations(ctx)
	if err != nil {
		app.Problem = "GitHub installations are temporarily unavailable"
		var status *forge.APIError
		if errors.As(err, &status) && status.StatusCode == 401 {
			app.Problem = "GitHub reading has stopped until " + grant.Login + " signs in again"
		}
		return app
	}
	if len(installs) == 0 {
		app.Problem = app.Name + " is not installed on any GitHub account yet; install it and choose its repositories"
		if slug != "" {
			app.ManageURL = "https://github.com/apps/" + url.PathEscape(slug) + "/installations/new"
		}
		return app
	}
	first := installs[0]
	if first.Name != "" {
		app.Name = first.Name
	} else if env.Value("CODEAF_GITHUB_APP_NAME") == "" && first.Slug != "" {
		app.Name = first.Slug
	}
	app.ManageURL = first.URL
	if app.ManageURL == "" {
		base := "https://github.com"
		if first.Account.Type == "Organization" {
			base += "/organizations/" + url.PathEscape(first.Account.Login)
		}
		app.ManageURL = fmt.Sprintf("%s/settings/installations/%d", base, first.ID)
	}
	if len(installs) == 1 {
		app.AccountType = first.Account.Type
	}
	app.Selection = "all"
	var accounts []string
	for _, row := range installs {
		accounts = append(accounts, row.Account.Login)
		if row.Selection != "all" {
			app.Selection = "selected"
		}
	}
	app.Account = strings.Join(accounts, ", ")
	return app
}
