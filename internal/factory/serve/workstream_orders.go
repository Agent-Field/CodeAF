package serve

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
)

// ── AN ORGANIZATION WORKSTREAM'S STANDING ORDERS, KEPT AND RUN HERE ────────
//
// factory/workstream_order.go says what an order is. This file is its routes
// and its clock:
//
//	GET    /v1/workstreams/{id}/orders          everyone who sees the workstream
//	POST   /v1/workstreams/{id}/orders          the person who looks after it
//	PATCH  /v1/workstreams/{id}/orders/{oid}    the same: {"on": bool}, {"trust": rung} or an edit
//	                                             (title, does, when, zone, budget_per_run_usd), If-Match: rev
//	DELETE /v1/workstreams/{id}/orders/{oid}    the same
//	POST   /v1/workstreams/{id}/orders/{oid}/run the same, If-Match: rev -> the order and its run's task (202)
//
// THE LIST SAYS WHETHER THIS SERVER RUNS THEM (`runs`). Orders run as the
// workstream's agent here, so a server that cannot run Afi (no runner, no
// model key) still keeps a draft switched off but refuses one that runs, and
// switching any one on: a capability that cannot work is absent, and a draft
// spends nothing until the operator adds the key.
//
// WHEN ONE COMES DUE, the server's own timer makes its run ONE TASK, made as
// the person who added the order and owned by the owner of incoming work:
//
//   - When "Start without asking" covers what one run may spend, the task
//     starts at once in its own seat (runTaskTurn), with the workstream's
//     tools and nothing else.
//   - Otherwise it waits on its owner with "Run … now?" (Go, Skip this one,
//     Not right). Go starts it in that same write, as whoever said go; Skip
//     this one and Not right leave it Stopped with why.
//
// A running order's task stops by the task's own Stop, as any Afi task does.
// A slot missed while the server was down is run ONCE, late.

// orderTimerFloor is the soonest the timer looks again at a slot already
// past, so a run it could not make is not retried a thousand times a second.
const orderTimerFloor = 2 * time.Second

var (
	errOrdersNotRun = errors.New("this organization's server cannot run an automation: the operator adds a model key first")
	errOrdersFull   = workstreamInvalid("a workstream keeps at most " + strconv.Itoa(factory.WorkstreamOrdersMost) + " automations")
)

// The words a run's Ask and its ends say. ONE SOURCE: the desk's wsOrders.ts
// spells the same Ask for a Personal order's run.
const (
	orderAskGo       = "go"
	orderAskSkip     = "skip"
	orderAskNotRight = "not_right"
	orderSkipped     = "Skipped this run"
	orderNotRight    = "Not right: this run did not go ahead"
)

func (h *Handler) workstreamOrderRoutes() {
	h.route("/v1/workstreams/{id}/orders", map[string]http.HandlerFunc{http.MethodGet: h.listWorkstreamOrders, http.MethodPost: h.createWorkstreamOrder})
	h.route("/v1/workstreams/{id}/orders/{oid}", map[string]http.HandlerFunc{http.MethodPatch: h.patchWorkstreamOrder, http.MethodDelete: h.deleteWorkstreamOrder})
	h.route("/v1/workstreams/{id}/orders/{oid}/events", map[string]http.HandlerFunc{http.MethodGet: h.listWorkstreamOrderEvents})
	h.route("/v1/workstreams/{id}/orders/{oid}/run", map[string]http.HandlerFunc{http.MethodPost: h.runWorkstreamOrderNow})
	h.orderSaidRoutes()
}

// orderView is one order as a client reads it: the order, and its schedule
// in words.
func orderView(o factory.WorkstreamOrder, rules factory.WorkstreamRules, now time.Time) api.WorkstreamOrder {
	return api.WorkstreamOrder{WorkstreamOrder: o, When: o.When(now), Trust: o.EffectiveTrust(rules)}
}

func (h *Handler) listWorkstreamOrders(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	all, err := h.config.Store.WorkstreamOrders(ws.ID)
	if h.failed(w, err) {
		return
	}
	now := h.clock()
	out := api.WorkstreamOrders{TrustOverrides: true, Runs: h.serverAgentServed(), CITriggers: h.ciWatchServed(r.Context()), Orders: make([]api.WorkstreamOrder, 0, len(all))}
	for _, o := range all {
		out.Orders = append(out.Orders, orderView(o, ws.RulesOrDefault(), now))
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) listWorkstreamOrderEvents(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	events, err := h.config.Store.WorkstreamOrderEvents(ws.ID, r.PathValue("oid"))
	if h.orderRefused(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.WorkstreamOrderEvents{Events: events})
}

// orderSteward is ws when v looks after it and may still change it; otherwise
// the refusal is written and ok is false.
func (h *Handler) orderSteward(w http.ResponseWriter, r *http.Request) (factory.OrgWorkstream, Viewer, bool) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return ws, v, false
	}
	if !v.canWrite(ws) || !v.stewards(ws) {
		h.fail(w, http.StatusForbidden, "only the person who looks after this workstream adds, switches or removes its automations")
		return ws, v, false
	}
	if ws.ArchivedAt != nil {
		h.fail(w, http.StatusConflict, "this workstream is archived")
		return ws, v, false
	}
	return ws, v, true
}

func (h *Handler) createWorkstreamOrder(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.orderSteward(w, r)
	if !ok {
		return
	}
	var body factory.WorkstreamOrderNew
	if !h.decode(w, r, &body, false) {
		return
	}
	desk, ok := h.deskAfiTurn(w, r, body.AfiTurnRef, wordsClaimAfi(body.WordsBy))
	if !ok {
		return
	}
	if body.On == nil || *body.On {
		// A reminder calls no model; everything else runs the agent.
		if body.Kind != factory.OrderKindReminder && !h.serverAgentServed() {
			h.fail(w, http.StatusConflict, errOrdersNotRun.Error())
			return
		}
	}
	if body.Trigger != nil {
		if !h.ciWatchServed(r.Context()) {
			h.fail(w, http.StatusConflict, errCINotWatched.Error())
			return
		}
		repo, linked := linkedRepo(ws, body.Trigger.Repo)
		if !linked {
			h.fail(w, http.StatusUnprocessableEntity, "a CI trigger watches a repository this workstream links as a source")
			return
		}
		body.Trigger.Repo = repo
	}
	call, fromAfi := agentCallOf(r)
	var sourceRev int
	if fromAfi {
		if call.agent != "afi" || call.turn == "" || body.On == nil || *body.On {
			h.fail(w, http.StatusForbidden, "Afi can only draft a paused automation in a private turn")
			return
		}
		sourceRev, ok = h.ifMatch(w, r)
		if !ok {
			return
		}
	}
	now := h.clock()
	made, err := factory.NewWorkstreamOrder(ws.ID, h.newTaskID(factory.ServerOrderPrefix)(), body, factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}, now)
	if h.taskRefused(w, err) {
		return
	}
	if made.On && !watchMayRun(made, ws) {
		h.fail(w, http.StatusConflict, errWatchNeedsTrust.Error())
		return
	}
	// Who wrote what each run will ask (factory.WorkstreamOrder.WordsBy).
	made.WordsBy = factory.WordsAuthor(wordsKind(r), body.WordsBy)
	err = h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		if fromAfi {
			if err := ow.RequireProjectRevision(ws.ID, sourceRev); err != nil {
				return err
			}
			current, found, err := h.config.Store.Workstream(ws.ID)
			if err != nil {
				return err
			}
			if !found || !v.canWrite(current) || !v.stewards(current) || current.ArchivedAt != nil {
				return store.ErrWorkstreamOrderGone
			}
		}
		all, err := ow.Orders(ws.ID)
		if err != nil {
			return err
		}
		if len(all) >= factory.WorkstreamOrdersMost {
			return errOrdersFull
		}
		if fromAfi {
			prefs, err := h.readAfiPreferences(ws.ID, v.Handle)
			if err != nil {
				return err
			}
			made.TrustOverride = factory.WorkstreamOrderTrust(firstNonEmpty(prefs.TrustDefault, "asks_first"))
		}
		if err := ow.Put(made, 0); err != nil {
			return err
		}
		if fromAfi {
			return ow.RecordTurnCreation(store.TurnCreation{WS: ws.ID, Person: v.Handle, Chat: call.chat, Turn: call.turn,
				ID: made.ID, Kind: "order", Rev: made.Rev, Deadline: now.Add(taskDeleteUndo)})
		}
		if desk != nil {
			return ow.RecordTurnCreation(store.TurnCreation{WS: ws.ID, Person: v.Handle, Chat: desk.chat, Turn: desk.turn,
				ID: made.ID, Kind: "order", Rev: made.Rev, Deadline: now.Add(taskDeleteUndo)})
		}
		return nil
	})
	if h.orderRefused(w, err) {
		return
	}
	h.recordWorkstream(r, ws.ID, "added automation", made.ID)
	h.publishWorkstreamPart(ws, api.PartOrders, made.ID, h.orgActor(r), made.Rev, false)
	h.scheduleOrderTimer()
	h.write(w, http.StatusCreated, orderView(made, ws.RulesOrDefault(), now))
}

func (h *Handler) patchWorkstreamOrder(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.orderSteward(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.WorkstreamOrderPatch
	if !h.decode(w, r, &body, false) {
		return
	}
	kinds := 0
	for _, set := range []bool{body.On != nil, body.Trust != nil, body.Edits()} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		h.fail(w, http.StatusUnprocessableEntity, "change one of on, trust, or the automation's words and timing")
		return
	}
	if _, fromAgent := agentCallOf(r); fromAgent {
		// An agent drafts a paused order (createWorkstreamOrder) and switches
		// one off; it never rewrites one that may already run, and never
		// switches one on, which may start spend.
		if body.Edits() {
			h.fail(w, http.StatusForbidden, "only a person edits an automation")
			return
		}
		if body.On != nil && *body.On {
			h.fail(w, http.StatusForbidden, "only a person switches an automation on")
			return
		}
	}
	if body.Trust != nil && !body.Trust.Valid() {
		h.fail(w, http.StatusUnprocessableEntity, "trust must be asks_first, earning or trusted")
		return
	}
	if body.On != nil && *body.On && !h.serverAgentServed() && !orderIsReminder(h, ws.ID, r.PathValue("oid")) {
		h.fail(w, http.StatusConflict, errOrdersNotRun.Error())
		return
	}
	now := h.clock()
	rules := ws.RulesOrDefault()
	var out factory.WorkstreamOrder
	err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(ws.ID, r.PathValue("oid"))
		if err != nil {
			return err
		}
		if cur.Rev != rev {
			return store.ErrWorkstreamOrderChanged
		}
		if body.On != nil {
			out = cur.Switch(*body.On, now)
			switch {
			case out.On && cur.At != "" && out.Next == "":
				return factory.TaskInvalid("that reminder's moment has passed: give it a new time")
			case out.On && !watchMayRun(out, ws):
				return errWatchNeedsTrust
			}
			return ow.Put(out, cur.Rev)
		}
		if body.Edits() {
			words := body.WordsBy
			if words == "" && body.Edit != nil {
				words = body.Edit.WordsBy
			}
			// Who wrote what each run will ask (factory.WorkstreamOrder.WordsBy).
			out, err = cur.Edited(body, factory.WordsAuthor(wordsKind(r), words), now)
			if err != nil {
				return err
			}
			return ow.Put(out, cur.Rev)
		}
		out = cur
		if cur.TrustOverride == *body.Trust {
			return nil
		}
		if *body.Trust == factory.OrderTrustTrusted && cur.WordsBy == factory.TaskByAfi {
			prefs, err := h.readAfiPreferences(ws.ID, cur.CreatedBy.ID)
			if err != nil {
				return err
			}
			if prefs.PromotionRuns > 0 {
				tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
				if err != nil {
					return err
				}
				var runs int
				for _, task := range tasks {
					if task.CameFrom.OrderID == cur.ID && task.State == factory.TaskDone {
						runs++
					}
				}
				if runs < prefs.PromotionRuns {
					return errAfiOrderPromotion
				}
			}
		}
		out = cur.WithTrust(*body.Trust, now)
		if err := ow.Put(out, cur.Rev); err != nil {
			return err
		}
		previous := cur.TrustOverride
		if previous == "" {
			previous = cur.EffectiveTrust(rules)
		}
		return ow.AppendTrustEvent(ws.ID, factory.WorkstreamOrderTrustEvent{
			Kind: "trust_changed", OrderID: out.ID, Actor: viewer.Handle, At: out.UpdatedAt,
			PreviousTrust: previous, NewTrust: out.TrustOverride, Rev: out.Rev,
		})
	})
	if h.orderRefused(w, err) {
		return
	}
	if out.Rev != rev {
		verb := "changed automation trust"
		if body.Edits() {
			verb = "edited automation"
		}
		if body.On != nil {
			verb = "switched off automation"
			if out.On {
				verb = "switched on automation"
			}
		}
		h.recordWorkstream(r, ws.ID, verb, out.ID)
		h.publishWorkstreamPart(ws, api.PartOrders, out.ID, h.orgActor(r), out.Rev, false)
		if body.On != nil || body.Edits() {
			h.scheduleOrderTimer()
		}
	}
	h.write(w, http.StatusOK, orderView(out, rules, now))
}

func (h *Handler) deleteWorkstreamOrder(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.orderSteward(w, r)
	if !ok {
		return
	}
	id := r.PathValue("oid")
	err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error { return ow.Delete(ws.ID, id) })
	if h.orderRefused(w, err) {
		return
	}
	h.recordWorkstream(r, ws.ID, "removed automation", id)
	h.publishWorkstreamPart(ws, api.PartOrders, id, h.orgActor(r), 0, true)
	h.scheduleOrderTimer()
	w.WriteHeader(http.StatusNoContent)
}

// orderRefused writes err as a person reads it; false when err is nil.
var errAfiOrderPromotion = errors.New("This Afi order has not met its completed-run promotion threshold")

func (h *Handler) orderRefused(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrWorkstreamOrderGone):
		h.fail(w, http.StatusNotFound, "that automation is not in this workstream")
	case errors.Is(err, store.ErrWorkstreamOrderChanged), errors.Is(err, store.ErrTaskStale):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
	case errors.Is(err, errAfiOrderPromotion), errors.Is(err, errWatchNeedsTrust):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errOrdersFull), errors.As(err, new(factory.TaskInvalid)):
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		h.failed(w, err)
	}
	return true
}

// ── the clock ──

// scheduleOrderTimer sets the timer for the soonest order due, or stops it
// when none is. Every change to an order and every run calls it.
func (h *Handler) scheduleOrderTimer() {
	if h.config.Store == nil {
		return
	}
	next, err := h.config.Store.NextWorkstreamOrder()
	if err != nil {
		return
	}
	h.ordersMu.Lock()
	defer h.ordersMu.Unlock()
	if h.ordersClosed {
		return
	}
	if h.ordersTimer != nil {
		h.ordersTimer.Stop()
		h.ordersTimer = nil
	}
	if next.IsZero() {
		return
	}
	wait := next.Sub(h.clock())
	if wait < orderTimerFloor {
		wait = orderTimerFloor
	}
	h.ordersTimer = time.AfterFunc(wait, func() {
		func() {
			defer guard.Recover("factory automations")
			h.runDueOrders(h.clock())
		}()
		h.scheduleOrderTimer()
	})
}

// closeOrders stops the timer for good.
func (h *Handler) closeOrders() {
	h.ordersMu.Lock()
	defer h.ordersMu.Unlock()
	h.ordersClosed = true
	if h.ordersTimer != nil {
		h.ordersTimer.Stop()
	}
	if h.chaseTimer != nil {
		h.chaseTimer.Stop()
	}
	if h.ciTimer != nil {
		h.ciTimer.Stop()
	}
}

// runDueOrders makes one run of every order due at now. On a server that
// cannot run Afi it makes none, and the orders wait: the first look after a
// key arrives runs each one once, late.
func (h *Handler) runDueOrders(now time.Time) {
	if h.config.Store == nil {
		return
	}
	due, err := h.config.Store.DueWorkstreamOrders(now)
	if err != nil {
		return
	}
	for _, o := range due {
		switch {
		case o.Speaks():
			// A reminder or a watch is never a task (workstream_order_said.go).
			h.fireSpeakingOrder(o, now)
		case h.serverAgentServed():
			h.runOrder(o, now)
		}
	}
}

// orderIsReminder says the order id of ws is a reminder, which runs no agent.
func orderIsReminder(h *Handler, ws, id string) bool {
	all, err := h.config.Store.WorkstreamOrders(ws)
	if err != nil {
		return false
	}
	for _, o := range all {
		if o.ID == id {
			return o.Kind == factory.OrderKindReminder
		}
	}
	return false
}

// runOrder counts one run of o and makes it a task: waiting on its owner's
// Go, or started at once when "Start without asking" covers it. The count is
// kept first, so a run that cannot be made is passed over, never retried.
func (h *Handler) runOrder(o factory.WorkstreamOrder, now time.Time) {
	var took factory.WorkstreamOrder
	var paused bool
	if err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(o.WS, o.ID)
		if err != nil {
			return err
		}
		if !cur.On || cur.NextAt().After(now) {
			return store.ErrWorkstreamOrderChanged
		}
		// "Pause after N runs": a streak of failed or turned-down runs
		// switches the order off instead of making another.
		if paused, err = h.afiOrderPaused(cur); err != nil {
			return err
		} else if paused {
			took = cur.Switch(false, now)
			return ow.Put(took, cur.Rev)
		}
		took = cur.Took(now)
		return ow.Put(took, cur.Rev)
	}); err != nil {
		return
	}
	if paused {
		if ws, found, err := h.config.Store.Workstream(o.WS); err == nil && found {
			by := factory.NormalizeHandle(took.CreatedBy.ID)
			h.recordAs(context.Background(), by, record.WorkstreamChanged, "paused automation after failed or turned-down runs in a row", orgObjectWorkstream+ws.ID, took.Title)
			h.publishWorkstreamPart(ws, api.PartOrders, took.ID, by, took.Rev, false)
		}
		return
	}
	ws, found, err := h.config.Store.Workstream(o.WS)
	if err != nil || !found || ws.ArchivedAt != nil {
		return
	}
	_, _ = h.startOrderRun(ws, took, factory.NormalizeHandle(took.CreatedBy.ID), now)
}

// makeOrderRun makes took's counted run a task in ws as the person who added
// the order, the way a run that came due (or a CI trigger) is made.
func (h *Handler) makeOrderRun(ws factory.OrgWorkstream, took factory.WorkstreamOrder, now time.Time) (factory.WorkstreamTask, error) {
	return h.startOrderRun(ws, took, factory.NormalizeHandle(took.CreatedBy.ID), now)
}

var errOrderRunNeedsCap = errors.New("set a budget per run on this order before running it now")

// startOrderRun makes the task one run of took asks for and, when the order
// starts alone, starts it, as starter. The project's team policy decides
// whether the order may run at all.
func (h *Handler) startOrderRun(ws factory.OrgWorkstream, took factory.WorkstreamOrder, starter string, now time.Time) (factory.WorkstreamTask, error) {
	policy, err := h.projectTeamResourcePolicy(ws)
	if err != nil {
		return factory.WorkstreamTask{}, err
	}
	if !policy.Allows("orders", took.ID) {
		return factory.WorkstreamTask{}, factory.TaskInvalid("this project's team does not allow this order to run")
	}
	// A paused project agent starts nothing by itself: the run waits on its
	// owner's Go, which is refused until the agent is resumed.
	alone := took.StartsAlone(ws.RulesOrDefault()) && ws.AgentPause == nil
	var made factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		kept, err := tw.Tasks(ws.ID)
		if err != nil {
			return err
		}
		if store.CountWorkstreamTasks(kept) >= factory.TasksMost {
			return factory.TaskInvalid("the workstream keeps as many tasks as it may")
		}
		made, err = factory.NewTask(ws.ID, h.newTaskID("tk_")(), orderTaskOf(took), took.CreatedBy, taskDefaultOwner(ws), kept, now)
		if err != nil {
			return err
		}
		// The run asks the order's words, written by whoever wrote the order.
		factory.StampWords(&made, took.WordsBy)
		if alone {
			made.State = factory.TaskRunning
		} else {
			made.State, made.Ask = factory.TaskNeeds, orderRunAsk(took, now)
		}
		if err := tw.Put(made, 0); err != nil {
			return err
		}
		if alone {
			// Last, with the write still open, as a person's Start does: a
			// run Afi cannot take keeps no task that says running.
			return h.runTaskTurn(ws, made, starter, taskWords(made))
		}
		return nil
	})
	if err != nil {
		if alone {
			h.stopTaskTurn(ws.ID, made.ID)
		}
		return factory.WorkstreamTask{}, err
	}
	h.recordAs(context.Background(), starter, record.WorkstreamChanged, "automation ran", orgObjectWorkstream+ws.ID, took.Title)
	h.publishTasks(ws, starter, made)
	h.publishWorkstreamPart(ws, api.PartOrders, took.ID, starter, took.Rev, false)
	return made, nil
}

// runWorkstreamOrderNow is a steward running an order once, now, at the
// revision read. ONLY AN ORDER WITH A BUDGET PER RUN RUNS ON REQUEST: that
// budget is the run's enforced bound, known before it starts. The order's
// schedule does not move.
func (h *Handler) runWorkstreamOrderNow(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.orderSteward(w, r)
	if !ok {
		return
	}
	if _, fromAgent := agentCallOf(r); fromAgent {
		h.fail(w, http.StatusForbidden, "only a person runs an automation now")
		return
	}
	if !h.serverAgentServed() {
		h.fail(w, http.StatusConflict, errOrdersNotRun.Error())
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	now := h.clock()
	var took factory.WorkstreamOrder
	err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(ws.ID, r.PathValue("oid"))
		if err != nil {
			return err
		}
		if cur.Rev != rev {
			return store.ErrWorkstreamOrderChanged
		}
		if cur.Speaks() {
			return factory.TaskInvalid("a reminder or a watch says its line when it is due; only work runs now")
		}
		if cur.BudgetPerRunUSD <= 0 {
			return errOrderRunNeedsCap
		}
		took = cur.RanNow(now)
		return ow.Put(took, cur.Rev)
	})
	if errors.Is(err, errOrderRunNeedsCap) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.orderRefused(w, err) {
		return
	}
	made, err := h.startOrderRun(ws, took, viewer.Handle, now)
	if h.taskRefused(w, err) {
		return
	}
	h.write(w, http.StatusAccepted, api.WorkstreamOrderRun{Order: orderView(took, ws.RulesOrDefault(), now), Task: made.ID})
}

// orderTaskOf is the task one run of o adds: Came from the order, done by
// Afi, in the order's group, its run's number naming it.
func orderTaskOf(o factory.WorkstreamOrder) factory.TaskCreate {
	return factory.TaskCreate{Title: o.Title, Request: o.Does, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
		CameFrom: &factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: o.ID, Name: o.Title, Run: o.Runs},
		Group:    &factory.TaskGroup{ID: factory.OrderGroupPrefix + o.ID, Name: o.Title, Kind: factory.TaskByOrder}}
}

// orderRunAsk is a run's "Run … now?".
func orderRunAsk(o factory.WorkstreamOrder, now time.Time) *factory.TaskAsk {
	return &factory.TaskAsk{ID: factory.OrderAskPrefix + strconv.FormatInt(o.Runs, 10), Title: "Run " + o.Title + " now?",
		Detail: o.Does, AskedAt: now.UTC().Format(time.RFC3339Nano),
		Options: []factory.TaskAskOption{{ID: orderAskGo, Label: "Go", Recommended: true}, {ID: orderAskSkip, Label: "Skip this one"}, {ID: orderAskNotRight, Label: "Not right"}}}
}

// orderAnswer reads an answer to a run's own Ask on a task an order made
// HERE: Go wakes Afi (wake), Skip this one and Not right stop the task with
// why. Any other answer, or an order's task a desk made, is left as it is.
func orderAnswer(t *factory.WorkstreamTask, askID, option string) (wake bool) {
	if t.CameFrom.Kind != factory.TaskByOrder || t.DoneBy.Kind != factory.TaskByAfi || !strings.HasPrefix(askID, factory.OrderAskPrefix) ||
		strings.TrimPrefix(askID, factory.OrderAskPrefix) != strconv.FormatInt(t.CameFrom.Run, 10) || !factory.ServerOrderTask(*t) {
		return false
	}
	switch option {
	case orderAskGo:
		return t.State == factory.TaskRunning
	case orderAskSkip:
		t.State, t.StateReason = factory.TaskStopped, orderSkipped
	case orderAskNotRight:
		t.State, t.StateReason = factory.TaskStopped, orderNotRight
	}
	return false
}
