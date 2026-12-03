package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func hostedSessionItem(it Item) bool {
	return it.Kind == store.SessionKind && hostedIDForm.MatchString(it.ID)
}

func (h *Handler) hostedPlacementDestination(v Viewer, id string) (factory.OrgWorkstream, error) {
	ws, err := h.chatMoveDestination(v, id)
	if err == nil && ws.Space {
		err = chatMoveRefusal{http.StatusNotFound, "workstream not found"}
	}
	return ws, err
}

func (h *Handler) hostedPlacementFailed(w http.ResponseWriter, err error) bool {
	var refusal chatMoveRefusal
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return true
	}
	return h.failed(w, err)
}

func (h *Handler) hostedDestination(w http.ResponseWriter, v Viewer, id string) (factory.OrgWorkstream, bool) {
	ws, err := h.hostedPlacementDestination(v, id)
	return ws, !h.hostedPlacementFailed(w, err)
}

func (h *Handler) visibleHostedWorkstream(v Viewer, parent Ref) string {
	if parent.ID == "" {
		return ""
	}
	ws, found, err := h.config.Store.Workstream(parent.ID)
	if err == nil && found && can(v, workstreamItem(ws), acl.VerbView) {
		return ws.ID
	}
	return ""
}

// Placement changes the registry alone. The host, charges and grants continue
// to use the original session and owner.
func (h *Handler) placeHostedSession(w http.ResponseWriter, r *http.Request, id, to string) {
	var result api.ResourceMoved
	var audience itemAudience
	var by string
	err := h.config.Store.WithResourceMove(func(move store.ResourceMove) error {
		v, err := h.itemViewer(r)
		if err != nil {
			return err
		}
		row, found, err := h.config.Store.Resource(store.SessionKind, id)
		if err != nil {
			return err
		}
		item := h.resourceItem(row, factory.OrgWorkstream{})
		if !found || !hostedRegistration(row) || !can(v, item, acl.VerbView) {
			return chatMoveRefusal{http.StatusNotFound, "resource not found"}
		}
		if v.Agent != nil || v.Handle != row.Owner.ID || !can(v, item, acl.VerbManage) {
			return chatMoveRefusal{http.StatusForbidden, "Only the session owner can change its workstream."}
		}
		ws, err := h.hostedPlacementDestination(v, to)
		if err != nil {
			return err
		}
		parent := workstreamResource(ws).ref
		if row.Parent != parent {
			row.Parent = parent
			if _, err := move.MoveResource(row, false); err != nil {
				return err
			}
			by = v.Handle
			audience = v.acc.audienceOf(item)
		}
		result.Resource = accessResourceWire(h.registeredResource(row, ws), v)
		result.Dropped = []api.GrantTuple{}
		return nil
	})
	if h.hostedPlacementFailed(w, err) {
		return
	}
	if by != "" {
		h.publishAccessEvent(result.Resource.ResourceRef, by, audience)
		h.recordOrg(r, record.ResourceAccessChanged, "placed", orgObjectResource+store.SessionKind+"/"+id, "")
	}
	h.write(w, http.StatusOK, result)
}
