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

var errReaderVerification = errors.New("GitHub App verification is temporarily unavailable. Open Sources again to retry.")

// A shared reader keeps its identity across rotation and refusal. An
// explicit grant has no session ID, so include its replacement receipt.
func readerIdentity(g gh.ReadGrant) string {
	if g.ClientID != "" {
		return g.Identity()
	}
	if g.Login == "" {
		return ""
	}
	return sessionHash(g.Login + "\x00" + g.GrantedAt.UTC().String() + "\x00" + g.Token)
}

func (h *Handler) verifySignIn(r *http.Request, s *accessSession) bool {
	s.clearReader()
	if h.mode() != api.FactoryTeam || s.githubClientID == "" || s.githubRefresh == "" || s.githubExpires.IsZero() || len(s.profile.Scopes) > 0 {
		return false
	}
	// Capture the predecessor before the verification request. A grant
	// installed while GitHub answers takes precedence over this sign-in.
	if operator := h.operatorLogin(r); gh.ServerApp() == nil && (operator == "" || profileHandle(*s) == operator) {
		if previous, err := gh.LoadReadGrant(gh.GrantPath(h.config.TokensPath)); err == nil {
			s.readerPredecessor = readerIdentity(previous)
		}
	}
	verified, pending := h.verifyReader(r, *s)
	s.readerVerifying = pending
	return verified
}

func (h *Handler) verifyReader(r *http.Request, s accessSession) (bool, bool) {
	var answer struct {
		Installations []struct{} `json:"installations"`
	}
	err := h.githubJSON(r, http.MethodGet, "https://api.github.com/user/installations", "", s.githubToken, &answer)
	if err == nil && answer.Installations != nil {
		return true, false
	}
	var status githubStatusError
	if errors.As(err, &status) && (status == 400 || status == 401 || status == 404 || status == 422) {
		return false, false
	}
	return false, true
}

func (s *accessSession) clearReader() {
	s.readerVerifying, s.readerPending, s.readerEventPending = false, false, false
	s.readerPredecessor = ""
}

// The session lock protects both the migration and its verification receipt.
func (h *Handler) prepareReader(s *accessSession, verified bool) {
	if verified {
		h.sessions.verifiedApp = s.githubClientID
		h.dropOldGitHub()
	}
	if (!verified && !s.readerVerifying) || gh.ServerApp() != nil || profileHandle(*s) != h.operatorLogin(nil) {
		s.clearReader()
		return
	}
	h.clearPendingReaders()
	s.readerPending = verified
}

// The caller holds the session lock through grant replacement.
func (h *Handler) clearPendingReaders() bool {
	changed := false
	for hash, old := range h.sessions.ids {
		if old.readerVerifying || old.readerPending || old.readerEventPending {
			old.clearReader()
			h.sessions.ids[hash] = old
			changed = true
		}
	}
	return changed
}

// The session and grant locks keep a poll from rotating the pair between
// this save and replacement. A session renewal must finish its own write first.
func (h *Handler) preserveReader(g gh.ReadGrant) (<-chan struct{}, error) {
	if g.SessionID == "" || g.ClientID != h.config.GitHubClientID || g.Expired {
		return nil, nil
	}
	for hash, s := range h.sessions.ids {
		if s.id != g.SessionID || s.githubClientID != g.ClientID || profileHandle(s) != g.Login || s.githubExpired {
			continue
		}
		if flight := h.sessions.refreshing[hash]; flight != nil {
			return flight.done, nil
		}
		if ok, err := h.sessionUsability(s); !ok || err != nil {
			return nil, err
		}
		if s.githubToken == g.Token && s.githubRefresh == g.Refresh {
			return nil, nil
		}
		s.githubToken, s.githubRefresh = g.Token, g.Refresh
		s.githubExpires, s.refreshExpires = g.Expires, g.RefreshExpires
		return nil, h.saveRotation(hash, s)
	}
	return nil, nil
}

func (h *Handler) waitForReader(ctx context.Context, done <-chan struct{}) error {
	h.sessions.mu.Unlock()
	defer h.sessions.mu.Lock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A reader failure cannot undo a claim. The pending session survives a
// restart, and an event retry must never overwrite a rotated grant.
func (h *Handler) finishReader(r *http.Request, hash string) error {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	return h.finishReaderLocked(r, hash)
}

func (h *Handler) finishReaderLocked(r *http.Request, hash string) error {
	s, ok := h.sessions.ids[hash]
	if !ok || (!s.readerVerifying && !s.readerPending && !s.readerEventPending) || !h.sessionUsable(s) || s.githubToken == "" || s.githubClientID != h.config.GitHubClientID || gh.ServerApp() != nil || profileHandle(s) != h.operatorLogin(r) {
		return nil
	}
	path := gh.GrantPath(h.config.TokensPath)
	existing, err := gh.LoadReadGrant(path)
	if err != nil {
		return err
	}
	if existing.Disconnected || existing.SessionID != s.id && (s.readerEventPending || readerIdentity(existing) != s.readerPredecessor) {
		s.clearReader()
		h.sessions.ids[hash] = s
		return h.saveSessions()
	}
	if s.readerVerifying {
		h.sessions.mu.Unlock()
		verified, pending := h.verifyReader(r, s)
		h.sessions.mu.Lock()
		current := h.sessions.ids[hash]
		if current.id != s.id || !current.readerVerifying || !h.sessionUsable(current) {
			return nil
		}
		if pending || current.githubToken != s.githubToken {
			return errReaderVerification
		}
		current.readerVerifying = false
		h.prepareReader(&current, verified)
		h.sessions.ids[hash] = current
		if err := h.saveSessions(); err != nil || !current.readerPending {
			return err
		}
		return h.finishReaderLocked(r, hash)
	}
	if h.sessions.refreshing[hash] != nil {
		return errReaderVerification
	}
	if s.readerPending && existing.SessionID != s.id {
		grant := gh.ReadGrant{Token: s.githubToken, Login: profileHandle(s), GrantedAt: h.now(), Refresh: s.githubRefresh, Expires: s.githubExpires, RefreshExpires: s.refreshExpires, ClientID: s.githubClientID, SessionID: s.id}
		wait, err := gh.ReplaceReadGrant(path, grant, h.preserveReader)
		if err != nil {
			return err
		}
		if wait != nil {
			if err := h.waitForReader(r.Context(), wait); err != nil {
				return err
			}
			return h.finishReaderLocked(r, hash)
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
	s.clearReader()
	h.sessions.ids[hash] = s
	return h.saveSessions()
}

func (h *Handler) retryReader(r *http.Request) error {
	if h.mode() != api.FactoryTeam || gh.ServerApp() != nil {
		return nil
	}
	session, ok := h.credential(r)
	if !ok || (!session.readerVerifying && !session.readerPending && !session.readerEventPending) {
		return nil
	}
	return h.finishReader(r, sessionHash(sessionCredential(r)))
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
		s.githubToken, s.githubRefresh, s.githubExpired = "", "", true
		s.clearReader()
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
	h.reposRead.mu.Lock()
	failed, accountsFailed, _ := strings.Cut(h.failedDiscoveryLocked(), "\n")
	h.reposRead.mu.Unlock()
	if len(active) == 0 {
		app.Problem = "The App is suspended on " + app.Account + ". Ask a GitHub organization owner to unsuspend the App."
	} else if errors.Is(err, forge.ErrNoReadableInstallation) {
		app.Problem = "GitHub could not read repositories on " + app.Account + ". Ask the account owner to check the App installation and choose its repositories."
	} else if failed == grant.Identity() && accountsFailed != "" {
		app.Problem = "The repository list is incomplete. GitHub could not read repositories on " + accountsFailed + ". Check the App installation and try again in Add repos."
	} else if failed == grant.Identity() {
		app.Problem = "GitHub could not finish listing repositories. Check the App installation and try again in Add repos."
	}
	return app
}

// A reversible reader is either this operator's shared App grant or an
// explicit disconnection. Never overwrite an administrator's token or a
// separate read grant that the sign-in cannot restore.
func (h *Handler) canChangeReader(s accessSession, grant gh.ReadGrant) bool {
	now := h.now()
	if h.mode() != api.FactoryTeam || h.config.TokensPath == "" || gh.ServerApp() != nil ||
		strings.TrimSpace(env.Value("GH_TOKEN")) != "" || strings.TrimSpace(env.Value("GITHUB_TOKEN")) != "" ||
		!strings.HasPrefix(s.id, "session_") || profileHandle(s) == "" || profileHandle(s) != h.operatorLogin(nil) ||
		s.githubClientID == "" || s.githubClientID != h.config.GitHubClientID || s.githubExpired ||
		s.githubRefresh == "" || s.githubToken == "" || !now.Before(s.githubExpires) ||
		(!s.refreshExpires.IsZero() && !now.Before(s.refreshExpires)) || len(s.profile.Scopes) > 0 {
		return false
	}
	return grant.Disconnected || grant.ClientID == s.githubClientID && grant.Login == profileHandle(s)
}

// The server runner publishes as the job's member. Only check the caller's
// own access when that runner is online. A busy runner still owns its queue.
func (h *Handler) githubAccountFacts(r *http.Request, grant gh.ReadGrant) (bool, string) {
	if h.mode() != api.FactoryTeam {
		return false, ""
	}
	s, ok := h.credential(r)
	if !ok || !strings.HasPrefix(s.id, "session_") || profileHandle(s) == "" {
		return false, ""
	}
	change := h.canChangeReader(s, grant)
	if h.workers == nil {
		return change, ""
	}
	limit := h.runnerOfflineAfter()
	h.workers.mu.RLock()
	online := h.organizationOnlineLocked(limit)
	h.workers.mu.RUnlock()
	if !online {
		return change, ""
	}
	key, err := h.memberGitHub(profileHandle(s))
	switch {
	case errors.Is(err, errGitHubExpired), errors.Is(err, gh.ErrGrantExpired):
		return change, "expired"
	case err != nil:
		return change, "unavailable"
	case key == "":
		return change, "missing"
	default:
		return change, "available"
	}
}

// The operator can explicitly reconnect using a verified GitHub App session.
// A personal publishing credential never crosses this door.
func (h *Handler) setGitHubReader(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) || !h.requireVerb(w, h.mode() == api.FactoryTeam && h.config.TokensPath != "") {
		return
	}
	operator := h.signedInOperator(r)
	if operator == "" {
		h.fail(w, http.StatusForbidden, "Sign in as the organization operator to change repository access.")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Enabled == nil {
		h.fail(w, http.StatusBadRequest, "Choose Connect or Disconnect.")
		return
	}
	current, err := gh.LoadReadGrant(gh.GrantPath(h.config.TokensPath))
	if h.failed(w, err) {
		return
	}
	s, ok := h.credential(r)
	if !ok || !h.canChangeReader(s, current) {
		h.fail(w, http.StatusConflict, "This sign-in cannot restore the organization’s reader. Ask the administrator to manage GitHub access.")
		return
	}
	if verified, _ := h.verifyReader(r, s); !verified {
		h.fail(w, http.StatusConflict, "Check the organization's GitHub App access and sign in again.")
		return
	}
	grant := gh.ReadGrant{Disconnected: true}
	if *body.Enabled {
		grant = gh.ReadGrant{Token: s.githubToken, Login: operator, GrantedAt: h.now(), Refresh: s.githubRefresh, Expires: s.githubExpires, RefreshExpires: s.refreshExpires, ClientID: s.githubClientID, SessionID: s.id}
	}
	if h.failed(w, h.replaceReadGrant(r, grant, s)) {
		return
	}
	h.write(w, http.StatusOK, struct{}{})
}
