package serve

import (
	"net/http"
	"sort"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (h *Handler) personSessionTarget(w http.ResponseWriter, r *http.Request) (string, accessSession, bool) {
	handle := factory.NormalizeHandle(r.PathValue("handle"))
	caller, _ := h.credential(r)
	if !personHandle.MatchString(handle) {
		h.fail(w, http.StatusUnprocessableEntity, "invalid person handle")
		return "", caller, false
	}
	if profileHandle(caller) != handle && !h.requireOperator(w, r) {
		return "", caller, false
	}
	if !h.isMember(handle) {
		h.fail(w, http.StatusNotFound, "person not found")
		return "", caller, false
	}
	return handle, caller, true
}

func (h *Handler) personSessions(w http.ResponseWriter, r *http.Request) {
	handle, caller, ok := h.personSessionTarget(w, r)
	if !ok {
		return
	}
	limit := 50
	query := r.URL.Query()
	if value := query.Get("limit"); value != "" {
		var err error
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			h.fail(w, http.StatusUnprocessableEntity, "limit must be between 1 and 100")
			return
		}
	}
	cursor := query.Get("cursor")
	out := api.PersonSessions{Sessions: []api.PersonSession{}}
	h.sessions.mu.Lock()
	for _, session := range h.sessions.ids {
		if session.id <= cursor || profileHandle(session) != handle || !h.sessionUsable(session) {
			continue
		}
		row := api.PersonSession{ID: session.id, Kind: deviceKind(session.device), OS: deviceOS(session.device), CreatedAt: session.created, Current: session.id == caller.id, Network: session.network}
		if !session.lastSeen.IsZero() {
			last := session.lastSeen
			row.LastSeenAt = &last
		}
		out.Sessions = append(out.Sessions, row)
	}
	h.sessions.mu.Unlock()
	sort.Slice(out.Sessions, func(i, j int) bool { return out.Sessions[i].ID < out.Sessions[j].ID })
	if len(out.Sessions) > limit {
		out.Sessions = out.Sessions[:limit]
		out.NextCursor = out.Sessions[limit-1].ID
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) revokePersonSession(w http.ResponseWriter, r *http.Request) {
	handle, _, ok := h.personSessionTarget(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	h.sessions.mu.Lock()
	for key, session := range h.sessions.ids {
		if session.id != id || profileHandle(session) != handle || !h.sessionUsable(session) {
			continue
		}
		// The immutable session ID identifies the exact sign-in to revoke.
		clearPhase(w)
		delete(h.sessions.ids, key)
		err := h.saveSessions()
		if err == nil {
			h.releaseToken(handle)
		}
		h.sessions.mu.Unlock()
		if !h.failed(w, err) {
			h.write(w, http.StatusOK, api.PersonSessionRevoked{ID: id})
		}
		return
	}
	h.sessions.mu.Unlock()
	h.fail(w, http.StatusNotFound, "session not found")
}
