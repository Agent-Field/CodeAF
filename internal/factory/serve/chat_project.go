package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) makeChatProject(w http.ResponseWriter, r *http.Request) {
	src, v, ok := h.findWorkstream(w, r)
	if !ok || !h.mayCreateResource(w, v) {
		return
	}
	chat, ok := h.chatOf(w, src, h.orgActor(r), r.PathValue("chat"))
	if !ok {
		return
	}
	var body api.AgentChatProject
	if !h.decode(w, r, &body, false) {
		return
	}
	var moved api.ResourceMoved
	var audience itemAudience
	var project factory.OrgWorkstream
	err := h.config.Store.WithResourceMove(func(move store.ResourceMove) error {
		var err error
		v, err = h.itemViewer(r)
		if err != nil {
			return err
		}
		now := h.clock().UTC()
		id, err := cell.NewID(now)
		if err != nil {
			return err
		}
		project = factory.OrgWorkstream{
			ID: workstreamIDPrefix + id, Rev: 1, Name: body.Name, Stage: api.WorkstreamShaping,
			Owner: api.WorkstreamOwner{Kind: api.OwnerPerson, ID: v.Handle}, Steward: v.Handle,
			Private:   v.acc.rules().Visibility(ItemWorkstream) == acl.Private,
			CreatedBy: v.Handle, CreatedAt: now, UpdatedAt: now,
			Pages: []factory.WorkstreamPage{defaultOverviewPage()},
		}
		if err := cleanWorkstream(&project, v.Handle, now); err != nil {
			return chatMoveRefusal{http.StatusUnprocessableEntity, err.Error()}
		}
		moved, audience, err = h.moveChat(move, v, chat, src.ID, &project)
		return err
	})
	var refusal chatMoveRefusal
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return
	}
	if h.accessFailed(w, err) {
		return
	}
	h.publishAccessEvent(moved.Resource.ResourceRef, v.Handle, audience)
	h.publishMovedChat(src.ID, project.ID, v.Handle, chat)
	h.recordOrg(r, record.ResourceAccessChanged, "moved", orgObjectResource+chatKind+"/"+chat, "")
	h.recordWorkstream(r, project.ID, "created workstream", "")
	h.publishWorkstreams(api.EventWorkstreamChanged, h.orgActor(r), nil, project)
	v.acc = h.access()
	h.syncStartWithoutAsking(project.ID)
	h.writeWorkstream(w, r, http.StatusCreated, project, v)
}
