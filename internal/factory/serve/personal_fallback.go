package serve

import (
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// Only the service identity can take another member's job. A display
// label on an operator's personal runner never gives it that authority.
// Caller holds workers.mu through assignment.
func (h *Handler) organizationOnlineLocked(limit time.Duration) bool {
	now := h.clock()
	for _, row := range h.workers.credentials {
		if lease.ServerRunner(row.Worker) && !row.Asleep && row.Needs == "" && now.Before(row.Last.Add(limit)) {
			return true
		}
	}
	return false
}

// A personal runner can use its own GitHub connection. Leave work queued
// for it even if the organization runner asks first or the computer is busy.
func (h *Handler) personalFallbackOnline(person, machine string, cutoff time.Time) bool {
	if h.config.OrganizationRunnersOnly || person == "" {
		return false
	}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	for _, row := range h.workers.credentials {
		w := row.Worker
		if lease.ServerRunner(w) || w.Handle != person || machine != "" && w.Machine != machine ||
			row.Needs != "" || !row.Last.After(cutoff) || h.workers.machineAsleepLocked(w) {
			continue
		}
		if h.workerSessionLive(row) {
			return true
		}
	}
	return false
}

func (h *Handler) organizationRunnerState(r *http.Request) string {
	if h.mode() != api.FactoryTeam || h.machineViewer(r) == "" {
		return ""
	}
	held, err := h.leases()
	if err != nil {
		return ""
	}
	state := api.RunnerOffline
	for _, computer := range h.executionCapacity(held) {
		if computer.owner != factory.ServerRunnerHandle {
			continue
		}
		if computer.used < computer.slots {
			return api.RunnerIdle
		}
		state = api.RunnerBusy
	}
	return state
}

// Only a registration bound to this exact device session is the app's to
// release. A CLI worker or another sign-in on a same-named computer stays.
func (h *Handler) releasePersonalRunner(w http.ResponseWriter, r *http.Request) {
	var body api.RunnerRelease
	if !h.decode(w, r, &body, false) {
		return
	}
	session, ok := h.credential(r)
	if !ok || profileHandle(session) == "" || bearer(r) == "" || strings.TrimSpace(body.Machine) == "" {
		h.fail(w, http.StatusForbidden, "a signed-in session and computer are required")
		return
	}
	parent := sessionHash(bearer(r))
	h.workers.mu.Lock()
	changed := false
	for key, row := range h.workers.credentials {
		if row.ParentSession == parent && row.Worker.Machine == body.Machine && row.Worker.Handle == profileHandle(session) {
			delete(h.workers.credentials, key)
			changed = true
		}
	}
	var err error
	if changed {
		err = h.workers.saveRegistry()
	}
	h.workers.mu.Unlock()
	h.finish(w, err)
}
