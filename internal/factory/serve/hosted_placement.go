package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func hostedSessionItem(it Item) bool {
	return it.Kind == store.SessionKind && hostedIDForm.MatchString(it.ID)
}

// placeHostedSession is POST /v1/resources/session/{id}/move for a hosted
// chat: the resource door's name for filing it in a project. It changes the
// same link POST /v1/hosted/sessions/{id}/project changes, under the same
// rule (fileHostedChat), and answers in this door's shape, the chat with the
// project as its parent. Taking a chat out of its project is the other door's
// `"project": ""`; a move always names where to.
func (h *Handler) placeHostedSession(w http.ResponseWriter, r *http.Request, v Viewer, id, to string) {
	if h.config.Hosted == nil || h.config.Hosted.state == nil {
		h.fail(w, http.StatusConflict, "a "+store.SessionKind+" cannot be moved yet; start a new one where you want it")
		return
	}
	if !h.mayCreateResource(w, v) {
		return
	}
	hs := h.config.Hosted.state
	// Deleting the chat takes the write lock, so no link outlives its chat.
	hs.registry.RLock()
	defer hs.registry.RUnlock()
	row, found, err := h.config.Store.Resource(store.SessionKind, id)
	if h.failed(w, err) {
		return
	}
	item := h.resourceItem(row, factory.OrgWorkstream{})
	if !found || !hostedRegistration(row) || !can(v, item, acl.VerbView) {
		h.fail(w, http.StatusNotFound, "resource not found")
		return
	}
	ws, err := h.fileHostedChat(r, v, item, id, to)
	if h.hostedFileFailed(w, err) {
		return
	}
	res := h.registeredResource(row, factory.OrgWorkstream{})
	project := workstreamItem(ws)
	res.project = &project
	h.write(w, http.StatusOK, api.ResourceMoved{Resource: accessResourceWire(res, v), Dropped: []api.GrantTuple{}})
}
