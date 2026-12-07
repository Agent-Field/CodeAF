package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (d *agentDoor) PrivateAfiCreation() bool { return d.turn != "" && d.agent == "" && !d.space }

// creationContext answers the project and its revision, and the standing
// orders with the revisions a pause must carry. The orders are read through
// the route a person's client reads, so the ids and revisions Afi is given
// are the ones the route accepts.
func (d *agentDoor) creationContext(ctx context.Context) (any, error) {
	ws, err := d.Workstream(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := d.call(ctx, d.h.listWorkstreamOrders, http.MethodGet, "/v1/workstreams/"+d.id+"/orders", nil, nil, -1)
	if err != nil {
		return nil, err
	}
	var orders api.WorkstreamOrders
	if err := json.Unmarshal(raw, &orders); err != nil {
		return nil, err
	}
	return map[string]any{"id": ws.ID, "rev": ws.Rev, "orders": orders.Orders}, nil
}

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
		// A reminder or a watch (factory.WorkstreamOrder.Kind): its line,
		// a watch's condition, look and once, and what one check may spend.
		Kind      string             `json:"kind"`
		Says      string             `json:"says"`
		Condition string             `json:"condition"`
		Look      *factory.OrderLook `json:"look"`
		Once      bool               `json:"once"`
		Budget    float64            `json:"budget_per_run_usd"`
	}
	if tool == "ws_creation_context" {
		return d.creationContext(ctx)
	}
	if err := agentArgs(args, &input); err != nil {
		return nil, err
	}
	if input.Rev == nil || *input.Rev <= 0 {
		return nil, errors.New("read the project revision with ws_creation_context first")
	}
	if input.Budget != 0 && input.Kind != factory.OrderKindWatch {
		// Afi names what one check of a watch may spend; work's budget is
		// the person's to set.
		return nil, errors.New("only a watch's draft names a budget per check")
	}
	var raw []byte
	var err error
	if tool == "ws_project_create" {
		raw, err = d.call(ctx, d.h.createWorkstream, http.MethodPost, "/v1/workstreams", nil,
			api.WorkstreamNew{Name: input.Name, Purpose: input.Purpose, Parent: d.id}, *input.Rev)
	} else {
		on := false
		raw, err = d.call(ctx, d.h.createWorkstreamOrder, http.MethodPost, "/v1/workstreams/"+d.id+"/orders", nil,
			factory.WorkstreamOrderNew{Title: input.Name, Does: input.Does, When: input.When, Zone: input.Zone, On: &on,
				Kind: input.Kind, Says: input.Says, Condition: input.Condition, Look: input.Look, Once: input.Once, BudgetPerRunUSD: input.Budget}, *input.Rev)
	}
	return json.RawMessage(raw), err
}

// pauseOrderFromAfi switches off one standing order through the PATCH a
// person's client sends, so the workstream's steward, revision and history
// rules are the route's own. Only the switch is sent: Afi never turns one on.
func (d *agentDoor) pauseOrderFromAfi(ctx context.Context, args json.RawMessage) (any, error) {
	if !d.PrivateAfiCreation() {
		return nil, errors.New("pausing an automation needs a private Afi project conversation")
	}
	var input struct {
		Order string `json:"order"`
		Rev   *int   `json:"rev"`
	}
	if err := agentArgs(args, &input); err != nil {
		return nil, err
	}
	order := strings.TrimSpace(input.Order)
	if order == "" {
		return nil, errors.New("invalid arguments: name the automation by the id ws_creation_context gives")
	}
	if input.Rev == nil || *input.Rev <= 0 {
		return nil, errors.New("read the automation's revision with ws_creation_context first")
	}
	off := false
	raw, err := d.call(ctx, d.h.patchWorkstreamOrder, http.MethodPatch, "/v1/workstreams/"+d.id+"/orders/"+url.PathEscape(order),
		map[string]string{"oid": order}, factory.WorkstreamOrderPatch{On: &off}, *input.Rev)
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
			h.recordWorkstream(r, ws.ID, "undid automation creation", effect.ID)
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
