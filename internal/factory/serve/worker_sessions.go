package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errWorkerSessionUnknown = errors.New("factory worker: parent session could not be checked")

func (h *Handler) workerSessionLive(row registeredWorker) bool {
	return h.withWorkerSession(row, nil) == nil
}

// withWorkerSession does not renew a person's idle timeout. For a new
// reservation it holds the same lock that removes device sessions, so a pull
// already in progress cannot reserve work after the session is revoked.
func (h *Handler) withWorkerSession(row registeredWorker, use func() error) error {
	if row.ParentSession != "" {
		h.sessions.mu.Lock()
		defer h.sessions.mu.Unlock()
		session, err := h.runnerParentSessionLocked(row.ParentSession)
		if err != nil {
			if errors.Is(err, errSessionEnded) || errors.Is(err, errGitHubExpired) {
				return err
			}
			return errors.Join(errWorkerSessionUnknown, err)
		}
		if profileHandle(session) != row.Worker.Handle || !h.teamAllows(row.Worker.Handle) {
			return errSessionEnded
		}
	}
	if use != nil {
		return use()
	}
	return nil
}

func (h *Handler) workerSessionRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errSessionEnded), errors.Is(err, errGitHubExpired):
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory worker"`)
		h.fail(w, http.StatusUnauthorized, "the runner's parent session has ended")
	case errors.Is(err, errWorkerSessionUnknown):
		h.fail(w, http.StatusBadGateway, "the runner's parent session could not be checked; try again")
	default:
		return false
	}
	return true
}

// runnerParentSessionLocked serves both liveness checks and admission from
// saved session facts, without refreshing credentials or marking activity.
func (h *Handler) runnerParentSessionLocked(key string) (accessSession, error) {
	if h.sessions.err != nil {
		return accessSession{}, h.sessions.err
	}
	session, ok := h.sessions.ids[key]
	if !ok || profileHandle(session) == "" {
		return accessSession{}, errSessionEnded
	}
	if session.terminalGitHubExpiry(h.now()) {
		return accessSession{}, errGitHubExpired
	}
	usable, err := h.sessionUsability(session)
	if err != nil {
		return accessSession{}, err
	}
	if !usable {
		return accessSession{}, errSessionEnded
	}
	return session, nil
}

func (h *Handler) runnerSessionCredential(r *http.Request) (accessSession, bool) {
	token := bearer(r)
	if token == "" {
		return accessSession{}, false
	}
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	session, err := h.runnerParentSessionLocked(sessionHash(token))
	h.setAuthError(r, err)
	return session, err == nil
}

func (h *Handler) runnerSession(w http.ResponseWriter, r *http.Request) {
	if h.mode() == api.FactoryTeam && h.config.OrganizationRunnersOnly {
		h.fail(w, http.StatusForbidden, "this organization only allows organization runners")
		return
	}
	session, ok := h.credential(r)
	if !ok {
		h.fail(w, http.StatusUnauthorized, "a live person session is required")
		return
	}
	h.write(w, http.StatusOK, api.RunnerSession{Factory: h.factory, SessionID: session.id})
}
