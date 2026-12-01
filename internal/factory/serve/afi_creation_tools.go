package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (d *agentDoor) PrivateAfiCreation() bool { return d.turn != "" && d.agent == "" && !d.space }

func (d *agentDoor) createFromAfi(ctx context.Context, tool string, args json.RawMessage) (any, error) {
	if !d.PrivateAfiCreation() {
		return nil, errors.New("these creations need a private Afi project conversation")
	}
	var input struct {
		Rev     *int   `json:"rev"`
		Name    string `json:"name"`
		Purpose string `json:"purpose"`
		When    string `json:"when"`
		Zone    string `json:"zone"`
		Does    string `json:"does"`
	}
	if tool == "ws_creation_context" {
		ws, err := d.Workstream(ctx)
		return map[string]any{"id": ws.ID, "rev": ws.Rev}, err
	}
	if err := agentArgs(args, &input); err != nil {
		return nil, err
	}
	if input.Rev == nil || *input.Rev <= 0 {
		return nil, errors.New("read the project revision with ws_creation_context first")
	}
	var raw []byte
	var err error
	if tool == "ws_project_create" {
		raw, err = d.call(ctx, d.h.createWorkstream, http.MethodPost, "/v1/workstreams", nil,
			api.WorkstreamNew{Name: input.Name, Purpose: input.Purpose, Parent: d.id}, *input.Rev)
	} else {
		on := false
		raw, err = d.call(ctx, d.h.createWorkstreamOrder, http.MethodPost, "/v1/workstreams/"+d.id+"/orders", nil,
			factory.WorkstreamOrderNew{Title: input.Name, Does: input.Does, When: input.When, Zone: input.Zone, On: &on}, *input.Rev)
	}
	return json.RawMessage(raw), err
}

func (h *Handler) undoAfiProjectOrOrder(r *http.Request, ws factory.OrgWorkstream, v Viewer, effect api.TurnEffect, apply bool) error {
	st := h.config.Store
	if effect.Kind == "order" {
		err := st.EditWorkstreamOrders(func(ow store.OrderWrite) error {
			current, found, err := st.Workstream(ws.ID)
			if err != nil {
				return err
			}
			if !found || !v.canWrite(current) || !v.stewards(current) || current.ArchivedAt != nil {
				return store.ErrWorkstreamOrderGone
			}
			order, err := ow.Order(ws.ID, effect.ID)
			if err != nil {
				return err
			}
			if order.Rev != effect.Rev {
				return store.ErrWorkstreamOrderChanged
			}
			if order.On || order.Runs != 0 {
				return store.ErrTurnDocumentInUse
			}
			if !h.clock().Before(effect.UndoUntil) {
				return store.ErrTurnDocumentExpired
			}
			if !apply {
				return nil
			}
			return ow.Delete(ws.ID, effect.ID)
		})
		if err == nil && apply {
			h.recordWorkstream(r, ws.ID, "undid order creation", effect.ID)
			h.publishWorkstreamPart(ws, api.PartOrders, effect.ID, v.Handle, 0, true)
			h.scheduleOrderTimer()
		}
		return err
	}
	project, found, err := st.Workstream(effect.ID)
	if err != nil {
		return err
	}
	if !found || project.Parent != ws.ID || !can(v, workstreamItem(project), acl.VerbManage) {
		return store.ErrFileGone
	}
	if len(project.Pages) != 1 {
		return store.ErrTaskStale
	}
	page := project.Pages[0].ID
	journal, err := h.docStore()
	if err != nil {
		return err
	}
	var before, saved factory.OrgWorkstream
	err = journal.WithHead("ws/"+project.ID+"/page/"+page, 0, func() error {
		before, saved, err = st.ArchiveTurnProject(ws.ID, project.ID, page, effect.Rev, effect.UndoUntil, h.clock,
			func(current factory.OrgWorkstream) bool { return can(v, workstreamItem(current), acl.VerbManage) }, apply)
		return err
	})
	if err == nil && apply {
		h.recordWorkstream(r, saved.ID, "undid project creation", "")
		h.publishWorkstreams(api.EventWorkstreamChanged, v.Handle, &before, saved)
	}
	return err
}
