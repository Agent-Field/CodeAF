package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errWorkerSessionEnded = errors.New("factory worker: parent session ended")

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
		session, ok := h.sessions.ids[row.ParentSession]
		if h.sessions.err != nil || !ok || row.Worker.Handle == "" ||
			profileHandle(session) != row.Worker.Handle || !h.teamAllows(row.Worker.Handle) || !h.sessionUsable(session) {
			return errWorkerSessionEnded
		}
	}
	if use != nil {
		return use()
	}
	return nil
}

// runnerSessionCredential observes the bearer session without refreshing or
// renewing it. The worker cannot keep a person signed in by polling.
func (h *Handler) runnerSessionCredential(r *http.Request) (accessSession, bool) {
	token := bearer(r)
	if token == "" {
		return accessSession{}, false
	}
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if h.sessions.err != nil {
		h.setAuthError(r, h.sessions.err)
		return accessSession{}, false
	}
	session, ok := h.sessions.ids[sessionHash(token)]
	if !ok || profileHandle(session) == "" || !h.sessionUsable(session) {
		h.setAuthError(r, errSessionEnded)
		return accessSession{}, false
	}
	return session, true
}

func (h *Handler) runnerSession(w http.ResponseWriter, r *http.Request) {
	session, ok := h.credential(r)
	if !ok {
		h.fail(w, http.StatusUnauthorized, "a live person session is required")
		return
	}
	h.write(w, http.StatusOK, api.RunnerSession{Factory: h.factory, SessionID: session.id})
}
