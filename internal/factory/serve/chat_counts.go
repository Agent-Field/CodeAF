package serve

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// workChatCounts counts the same own server chats Work lists across active
// projects and the caller's space, without loading conversations.
func (h *Handler) workChatCounts(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	me := h.orgActor(r)
	if me == "" || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "sign in as a person to count your chats")
		return
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	var counts api.WorkChatCounts
	for _, ws := range all {
		if ws.ArchivedAt != nil || !v.canSee(ws) {
			continue
		}
		dir := h.chatsDir(ws.ID, me)
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if h.failed(w, err) {
			return
		}
		for _, entry := range entries {
			id := entry.Name()
			if !entry.IsDir() || !chatIDPattern.MatchString(id) {
				continue
			}
			if _, ok := readChatMeta(filepath.Join(dir, id)); !ok {
				continue
			}
			counts.Total++
			// An unloaded chat cannot be working. Reading its transcript
			// would load it solely to discover that it is idle.
			h.agentDesk.mu.Lock()
			a := h.agentDesk.agents[agentSeat{ws.ID, me, id}]
			if a != nil && (a.state.State == api.AgentWorking || a.state.State == api.AgentStopping) {
				counts.Running++
			}
			h.agentDesk.mu.Unlock()
		}
	}
	h.write(w, http.StatusOK, counts)
}
