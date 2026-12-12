package serve

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
)

const githubRefreshBefore = gh.RefreshBefore

var errGitHubExpired = errors.New("GitHub sign-in has expired; sign in again")
var errSessionEnded = errors.New("factory session has ended; sign in again")

type authErrorKey struct{}
type authErrorState struct {
	err           error
	hadSession    bool
	githubRetryAt time.Time
}

func (h *Handler) setAuthError(r *http.Request, err error) {
	if err == nil {
		return
	}
	if state, ok := r.Context().Value(authErrorKey{}).(*authErrorState); ok {
		state.err = err
	}
}

// authFailed preserves a GitHub authentication failure instead of disguising
// it as an empty queue or a missing job. Transient refresh failures retain the
// session and answer 502, so the caller can retry without signing in again.
func (h *Handler) authFailed(w http.ResponseWriter, r *http.Request) bool {
	state, ok := r.Context().Value(authErrorKey{}).(*authErrorState)
	if !ok || state.err == nil {
		return false
	}
	if errors.Is(state.err, gh.ErrGrantStorage) {
		h.fail(w, http.StatusBadGateway, "The server could not save GitHub access. Check server storage and try again.")
		return true
	}
	if errors.Is(state.err, errGitHubExpired) || errors.Is(state.err, errSessionEnded) {
		reason := api.ReasonGitHubExpired
		if errors.Is(state.err, errSessionEnded) {
			reason = factory.LinkExpired
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory"`)
		h.write(w, http.StatusUnauthorized, api.AuthFailure{Factory: h.factory,
			Error: state.err.Error(), Reason: reason, RequestID: requestID()})
	} else {
		h.fail(w, http.StatusBadGateway, "factory sign-in is unavailable; try again")
	}
	return true
}

func authRequest(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), authErrorKey{}, &authErrorState{}))
}

// linkedGitHubSession keeps an original invite bearer on the same refreshed
// GitHub credential as its signed-in handle, including after a restart.
func (h *Handler) linkedGitHubSession(r *http.Request, handle string) (accessSession, bool) {
	h.sessions.mu.Lock()
	key := ""
	var latest accessSession
	for hash, s := range h.sessions.ids {
		if profileHandle(s) != handle || !h.now().Before(s.expires) {
			continue
		}
		if key == "" || (!s.githubExpired && latest.githubExpired) || (s.githubExpired == latest.githubExpired && s.created.After(latest.created)) {
			key, latest = hash, s
		}
	}
	h.sessions.mu.Unlock()
	if key == "" {
		return accessSession{}, false
	}
	return h.liveSessionHash(r, key)
}

func (s *accessSession) setGitHub(exchange gh.DeviceExchange, now time.Time) {
	s.githubToken, s.githubRefresh = exchange.AccessToken, exchange.RefreshToken
	s.githubExpires, s.refreshExpires = time.Time{}, time.Time{}
	if exchange.ExpiresIn > 0 {
		s.githubExpires = now.Add(time.Duration(exchange.ExpiresIn) * time.Second)
	}
	if exchange.RefreshExpiresIn > 0 {
		s.refreshExpires = now.Add(time.Duration(exchange.RefreshExpiresIn) * time.Second)
	}
}

func (s accessSession) gitHubRefreshDue(now time.Time) bool {
	return !s.githubExpires.IsZero() && !now.Before(s.githubExpires.Add(-githubRefreshBefore))
}

// terminalGitHubExpiry decides whether renewal is already known to be
// impossible from the saved expiry and refresh information.
func (s accessSession) terminalGitHubExpiry(now time.Time) bool {
	if s.githubExpired {
		return true
	}
	if !s.gitHubRefreshDue(now) {
		return false
	}
	if s.githubRefresh == "" {
		return !now.Before(s.githubExpires)
	}
	return !s.refreshExpires.IsZero() && !now.Before(s.refreshExpires)
}

type sessionRefresh struct {
	done chan struct{}
	err  error
}

// The caller holds sessions.mu on entry and return. Only the owner of
// this session's exchange may spend its rotating refresh token.
func (h *Handler) refreshSession(ctx context.Context, hash string, session *accessSession) error {
	if !session.gitHubRefreshDue(h.now()) {
		return nil
	}
	if flight := h.sessions.refreshing[hash]; flight != nil {
		h.sessions.mu.Unlock()
		select {
		case <-ctx.Done():
			h.sessions.mu.Lock()
			return ctx.Err()
		case <-flight.done:
		}
		h.sessions.mu.Lock()
		if flight.err != nil {
			return flight.err
		}
		current := h.sessions.ids[hash]
		if current.id != session.id || !h.sessionUsable(current) {
			return errSessionEnded
		}
		*session = current
		return nil
	}
	if h.sessions.refreshing == nil {
		h.sessions.refreshing = make(map[string]*sessionRefresh)
	}
	flight := &sessionRefresh{done: make(chan struct{})}
	h.sessions.refreshing[hash] = flight
	h.sessions.mu.Unlock()
	next, err := h.renewSession(ctx, *session)
	h.sessions.mu.Lock()
	defer func() { delete(h.sessions.refreshing, hash); close(flight.done) }()
	current, ok := h.sessions.ids[hash]
	switch {
	case !ok || current.id != session.id || current.githubRefresh != session.githubRefresh || current.githubExpired:
		flight.err = errSessionEnded
	case errors.Is(err, gh.ErrGrantExpired):
		flight.err = h.endGitHubLocked(hash)
		if errors.Is(err, gh.ErrGrantStorage) {
			flight.err = errors.Join(flight.err, gh.ErrGrantStorage)
		}
	case err != nil:
		flight.err = err
	default:
		if next.githubToken != current.githubToken || next.githubRefresh != current.githubRefresh || !next.githubExpires.Equal(current.githubExpires) || !next.refreshExpires.Equal(current.refreshExpires) {
			current.githubToken, current.githubRefresh = next.githubToken, next.githubRefresh
			current.githubExpires, current.refreshExpires = next.githubExpires, next.refreshExpires
			flight.err = h.saveRotation(hash, current)
		}
		if flight.err == nil && !h.sessionUsable(current) {
			flight.err = errSessionEnded
		}
		*session = current
	}
	return flight.err
}

func (s accessSession) linkedReader(g gh.ReadGrant) bool {
	return s.githubClientID != "" && g.ClientID == s.githubClientID && g.SessionID == s.id && g.Login == profileHandle(s)
}

func (h *Handler) renewSession(ctx context.Context, session accessSession) (accessSession, error) {
	now := h.now()
	// The originating session follows the durable grant even when a poll renewed it first.
	if session.id != "" && session.githubClientID != "" && h.mode() == api.FactoryTeam && profileHandle(session) == h.operatorLogin(nil) {
		grant, err := gh.LoadReadGrant(gh.GrantPath(h.config.TokensPath))
		if err == nil && session.linkedReader(grant) {
			grant, err = h.currentGrant(ctx)
			if err != nil {
				return session, err
			}
			if session.linkedReader(grant) {
				session.githubToken, session.githubRefresh = grant.Token, grant.Refresh
				session.githubExpires, session.refreshExpires = grant.Expires, grant.RefreshExpires
				return session, nil
			}
		}
	}
	if session.terminalGitHubExpiry(now) {
		return session, gh.ErrGrantExpired
	}
	if session.githubRefresh == "" {
		return session, nil
	}
	exchange, err := gh.RefreshDevice(ctx, h.githubClient(), h.config.GitHubClientID, session.githubRefresh)
	if err == nil {
		session.setGitHub(exchange, h.now())
	}
	return session, err
}

func (h *Handler) saveRotation(hash string, session accessSession) error {
	h.sessions.ids[hash] = session
	if session.profile != nil {
		h.viewer.see(*session.profile, session.created, session.lastSeen, session.githubToken)
	}
	if err := h.saveSessions(); err != nil {
		// GitHub has already rotated the token. Do not serve a replacement
		// that cannot survive restart, or keep using the invalid old token.
		h.sessions.err = err
		return err
	}
	return nil
}

// endGitHubLocked keeps a hash-only tombstone until the factory session's own
// expiry so repeated requests and restarts still explain why sign-in ended.
func (h *Handler) endGitHubLocked(hash string) error {
	s := h.sessions.ids[hash]
	s.githubExpired = true
	s.clearReader()
	s.githubToken, s.githubRefresh = "", ""
	h.sessions.ids[hash] = s
	h.releaseToken(profileHandle(s))
	if err := h.saveSessions(); err != nil {
		h.sessions.err = err
		return errors.Join(errGitHubExpired, gh.ErrGrantStorage)
	}
	return errGitHubExpired
}

func (h *Handler) endGitHub(r *http.Request, token string) {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	for hash, s := range h.sessions.ids {
		if s.githubToken == token {
			if err := h.endGitHubLocked(hash); err != errGitHubExpired {
				h.setAuthError(r, err)
				return
			}
		}
	}
	h.setAuthError(r, errGitHubExpired)
}
