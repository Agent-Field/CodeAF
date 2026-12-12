package serve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

func (h *Handler) currentGrant(ctx context.Context) (gh.ReadGrant, error) {
	return gh.CurrentGrant(ctx, gh.GrantPath(h.config.TokensPath), h.githubClient(), h.now)
}

// The slug declares shared App mode for migration only. Installing a
// reader still requires proof from GitHub during device sign-in.
func (h *Handler) verifyMigration() bool {
	id := h.config.GitHubClientID
	if id == "" || h.mode() != api.FactoryTeam {
		return false
	}
	if h.sessions.verifiedApp == id {
		return true
	}
	if grant, err := gh.LoadReadGrant(gh.GrantPath(h.config.TokensPath)); err == nil && grant.ClientID == id {
		h.sessions.verifiedApp = id
		return true
	}
	return strings.TrimSpace(env.Value("CODEAF_GITHUB_APP_SLUG")) != ""
}

func (h *Handler) verifiedSignIn(r *http.Request, s accessSession) bool {
	if h.mode() != api.FactoryTeam || s.githubClientID == "" || s.githubRefresh == "" || s.githubExpires.IsZero() || len(s.profile.Scopes) > 0 {
		return false
	}
	var answer struct {
		Installations []struct{} `json:"installations"`
	}
	return h.githubJSON(r, http.MethodGet, "https://api.github.com/user/installations", "", s.githubToken, &answer) == nil && answer.Installations != nil
}

// The session lock protects both the migration and its verification receipt.
func (h *Handler) prepareReader(s *accessSession, verified bool) {
	s.readerPending, s.readerEventPending = false, false
	if !verified {
		return
	}
	h.sessions.verifiedApp = s.githubClientID
	h.dropOldGitHub()
	if gh.ServerApp() != nil || profileHandle(*s) != h.operatorLogin(nil) {
		return
	}
	h.clearPendingReaders()
	s.readerPending = true
}

// The caller holds the session lock through grant replacement.
func (h *Handler) clearPendingReaders() bool {
	changed := false
	for hash, old := range h.sessions.ids {
		if old.readerPending || old.readerEventPending {
			old.readerPending, old.readerEventPending = false, false
			h.sessions.ids[hash] = old
			changed = true
		}
	}
	return changed
}

// A reader failure cannot undo a claim. The pending session survives a
// restart, and an event retry must never overwrite a rotated grant.
func (h *Handler) finishReader(r *http.Request, hash string, retry bool) error {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	s, ok := h.sessions.ids[hash]
	if !ok || (!s.readerPending && !s.readerEventPending) || !h.sessionUsable(s) || s.githubToken == "" || s.githubClientID != h.config.GitHubClientID || gh.ServerApp() != nil || profileHandle(s) != h.operatorLogin(r) {
		return nil
	}
	path := gh.GrantPath(h.config.TokensPath)
	var existing gh.ReadGrant
	if retry || s.readerEventPending {
		var err error
		existing, err = gh.LoadReadGrant(path)
		if err != nil {
			return err
		}
		if existing.SessionID != s.id && (existing.Login != "" || s.readerEventPending) {
			s.readerPending, s.readerEventPending = false, false
			h.sessions.ids[hash] = s
			return h.saveSessions()
		}
	}
	if s.readerPending && existing.SessionID != s.id {
		grant := gh.ReadGrant{Token: s.githubToken, Login: profileHandle(s), GrantedAt: h.now(), Refresh: s.githubRefresh, Expires: s.githubExpires, RefreshExpires: s.refreshExpires, ClientID: s.githubClientID, SessionID: s.id}
		if err := gh.SaveReadGrant(path, grant); err != nil {
			return err
		}
	}
	if s.readerPending {
		s.readerPending, s.readerEventPending = false, true
		h.sessions.ids[hash] = s
		if err := h.saveSessions(); err != nil {
			return err
		}
	}
	if err := h.recordReadGrant(r); err != nil {
		return err
	}
	s.readerEventPending = false
	h.sessions.ids[hash] = s
	return h.saveSessions()
}

func (h *Handler) retryReader(r *http.Request) error {
	if h.mode() != api.FactoryTeam || gh.ServerApp() != nil {
		return nil
	}
	session, ok := h.credential(r)
	if !ok || (!session.readerPending && !session.readerEventPending) {
		return nil
	}
	return h.finishReader(r, sessionHash(sessionCredential(r)), true)
}

// The caller holds the session lock or is restoring the store at startup.
// Before client IDs were recorded, a refresh token distinguished an expiring
// sign-in from an old all-repositories OAuth sign-in.
func (h *Handler) dropOldGitHub() bool {
	id := h.config.GitHubClientID
	if id == "" || h.mode() != api.FactoryTeam {
		return false
	}
	changed := false
	for hash, s := range h.sessions.ids {
		if s.githubToken == "" || s.githubClientID == id {
			continue
		}
		if s.githubClientID == "" && s.githubRefresh != "" {
			continue
		}
		s.githubToken, s.githubRefresh, s.githubExpired, s.readerPending, s.readerEventPending = "", "", true, false, false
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
	if errors.Is(err, gh.ErrGrantStorage) {
		app.Problem = "The organization could not save renewed GitHub access. Check server storage and try again."
		return app
	}
	if err != nil || current.SessionID != grant.SessionID {
		app.Problem = "GitHub is temporarily unavailable"
		return app
	}
	client := h.githubClient()
	installs, err := forge.NewClient(current.Token).WithHTTPClient(&client).InstallationStatus(ctx)
	if err != nil && !errors.Is(err, forge.ErrNoReadableInstallation) {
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
	firstInstall := installs[0]
	active := slices.DeleteFunc(installs, func(i forge.UserInstallation) bool { return i.SuspendedAt != nil })
	if len(active) == 0 {
		installs = []forge.UserInstallation{firstInstall}
	} else {
		installs = active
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
	if len(active) == 0 {
		app.Problem = "The App is suspended on " + app.Account + ". Ask a GitHub organization owner to unsuspend the App."
	} else if errors.Is(err, forge.ErrNoReadableInstallation) {
		app.Problem = "GitHub could not read repositories on " + app.Account + ". Ask the account owner to check the App installation and choose its repositories."
	}
	return app
}
