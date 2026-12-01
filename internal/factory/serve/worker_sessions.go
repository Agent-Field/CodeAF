package serve

import "errors"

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
