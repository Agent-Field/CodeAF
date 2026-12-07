package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// ── AN ORGANIZATION'S REMINDERS AND WATCHES (factory/workstream_order.go Kind) ──
//
//	GET  /v1/orders/said                                  the caller's waiting lines
//	POST /v1/workstreams/{id}/orders/{oid}/said/dismiss   its maker dismisses its lines up to a run
//
// A REMINDER OR A WATCH IS NEVER WORK AND ITS RUN IS NEVER A TASK. When one
// fires, its line is kept on the order (LastSaid) and said TO THE PERSON WHO
// MADE IT: their Inbox (Needs you) and Afi's Today read it from the list here
// until they dismiss it, in either place.
//
//   - A reminder calls no model, so even a server that cannot run Afi keeps
//     and fires one. A moment fires once and is then off.
//   - A watch's check IS WORK: one turn of the workstream's agent, as the
//     order's maker, with the workstream's reading tools and the web and
//     nothing that changes anything ([watchCheckDoor]), capped at the order's
//     budget per check. It runs only where "Start without asking" covers that
//     budget, so switching one on elsewhere is refused (errWatchNeedsTrust):
//     no check ever runs unapproved and none waits on a question every hour.
//     It speaks on the change to yes; a once-watch is then off.

var errWatchNeedsTrust = errors.New("a watch checks on its own each time it is due, as a turn of this workstream's agent: switch it on once Start without asking covers its budget per check")

func (h *Handler) orderSaidRoutes() {
	h.route("/v1/orders/said", map[string]http.HandlerFunc{http.MethodGet: h.listOrdersSaid})
	h.route("/v1/workstreams/{id}/orders/{oid}/said/dismiss", map[string]http.HandlerFunc{http.MethodPost: h.dismissOrderSaid})
}

// watchMayRun says watch o may check on its own under ws's rules.
func watchMayRun(o factory.WorkstreamOrder, ws factory.OrgWorkstream) bool {
	return o.Kind != factory.OrderKindWatch || (o.EffectiveTrust(ws.RulesOrDefault()) == factory.OrderTrustTrusted && o.StartsAlone(ws.RulesOrDefault()))
}

func (h *Handler) listOrdersSaid(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	me := factory.NormalizeHandle(v.Handle)
	out := api.OrdersSaid{Lines: []api.OrderSaidLine{}}
	if v.Agent != nil || me == "" {
		h.write(w, http.StatusOK, out)
		return
	}
	all, err := h.config.Store.SpeakingWorkstreamOrders()
	if h.failed(w, err) {
		return
	}
	seen := map[string]*factory.OrgWorkstream{}
	for _, o := range all {
		said, open := o.SaidOpen()
		if !open || factory.NormalizeHandle(o.CreatedBy.ID) != me {
			continue
		}
		ws, cached := seen[o.WS]
		if !cached {
			got, found, err := h.config.Store.Workstream(o.WS)
			if h.failed(w, err) {
				return
			}
			if found && v.canSee(got) && got.ArchivedAt == nil {
				ws = &got
			}
			seen[o.WS] = ws
		}
		if ws == nil {
			continue
		}
		out.Lines = append(out.Lines, api.OrderSaidLine{WS: ws.ID, WSName: ws.Name, Order: o.ID, Title: o.Title, Kind: o.Kind, Condition: o.Condition, OrderSaid: said})
	}
	// Newest first.
	for i, j := 0, len(out.Lines)-1; i < j; i, j = i+1, j-1 {
		out.Lines[i], out.Lines[j] = out.Lines[j], out.Lines[i]
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) dismissOrderSaid(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	var body api.OrderSaidDismiss
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Run < 1 {
		h.fail(w, http.StatusUnprocessableEntity, "run is the run whose line is dismissed")
		return
	}
	me := factory.NormalizeHandle(v.Handle)
	var out factory.WorkstreamOrder
	err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(ws.ID, r.PathValue("oid"))
		if err != nil {
			return err
		}
		if v.Agent != nil || me == "" || factory.NormalizeHandle(cur.CreatedBy.ID) != me {
			return errNotTheMaker
		}
		out = cur
		if body.Run <= cur.SaidDismissed {
			return nil
		}
		out.SaidDismissed = body.Run
		out.Rev, out.UpdatedAt = cur.Rev+1, h.clock().UTC().Format(time.RFC3339Nano)
		return ow.Put(out, cur.Rev)
	})
	if errors.Is(err, errNotTheMaker) {
		h.fail(w, http.StatusForbidden, err.Error())
		return
	}
	if h.orderRefused(w, err) {
		return
	}
	h.publishWorkstreamPart(ws, api.PartOrders, out.ID, me, out.Rev, false)
	said, _ := out.SaidOpen()
	h.write(w, http.StatusOK, api.OrderSaidLine{WS: ws.ID, WSName: ws.Name, Order: out.ID, Title: out.Title, Kind: out.Kind, Condition: out.Condition, OrderSaid: said})
}

var errNotTheMaker = errors.New("only the person who made this reminder or watch dismisses what it said")

// fireSpeakingOrder is one due slot of a reminder or a watch. A reminder
// says its line now; a watch starts its check, or passes the slot over where
// it may not check alone.
func (h *Handler) fireSpeakingOrder(o factory.WorkstreamOrder, now time.Time) {
	ws, found, err := h.config.Store.Workstream(o.WS)
	if err != nil || !found || ws.ArchivedAt != nil {
		return
	}
	check := o.Kind == factory.OrderKindWatch && h.serverAgentServed() && watchMayRun(o, ws) && ws.AgentPause == nil
	var took factory.WorkstreamOrder
	if err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(o.WS, o.ID)
		if err != nil {
			return err
		}
		if !cur.On || cur.NextAt().After(now) {
			return store.ErrWorkstreamOrderChanged
		}
		switch {
		case cur.Kind == factory.OrderKindReminder:
			took = cur.Said(now, "", "")
		default:
			// The slot is taken before the check runs, so a slow check never
			// runs twice for one slot; the judgment lands with [Looked].
			took = cur
			took.Next = ""
			if at := cur.NextAfter(now); !at.IsZero() {
				took.Next = at.UTC().Format(time.RFC3339Nano)
			}
			took.Rev, took.UpdatedAt = cur.Rev+1, now.UTC().Format(time.RFC3339Nano)
		}
		return ow.Put(took, cur.Rev)
	}); err != nil {
		return
	}
	if o.Kind == factory.OrderKindReminder {
		h.recordAs(context.Background(), factory.NormalizeHandle(took.CreatedBy.ID), record.WorkstreamChanged, "automation ran", orgObjectWorkstream+ws.ID, took.Title)
		h.publishWorkstreamPart(ws, api.PartOrders, took.ID, factory.NormalizeHandle(took.CreatedBy.ID), took.Rev, false)
		return
	}
	if check {
		h.startWatchCheck(ws, took, now)
	}
}

// watchChecks keeps one check per order in hand at a time.
var watchChecks sync.Map

// startWatchCheck runs one check of watch o as a turn of the workstream's
// agent, as its maker, within its budget per check, and lands the judgment.
func (h *Handler) startWatchCheck(ws factory.OrgWorkstream, o factory.WorkstreamOrder, now time.Time) {
	key := ws.ID + "/" + o.ID
	if _, busy := watchChecks.LoadOrStore(key, true); busy {
		return
	}
	maker := factory.NormalizeHandle(o.CreatedBy.ID)
	d := &h.agentDesk
	d.mu.Lock()
	if d.ctx == nil {
		d.ctx, d.stop = context.WithCancel(context.Background())
	}
	if d.ctx.Err() != nil {
		d.mu.Unlock()
		watchChecks.Delete(key)
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.wg.Add(1)
	d.mu.Unlock()
	var mu sync.Mutex
	var answer string
	door := &watchCheckDoor{d: &agentDoor{h: h, id: ws.ID, asker: maker}}
	budget := o.BudgetPerRunUSD
	// Each check starts from nothing: its folder is made new and removed
	// after, so no check's conversation grows from the last one's.
	dir := filepath.Join(h.sharedAgentDir(ws.ID), "watches", o.ID)
	_ = os.RemoveAll(dir)
	run := AgentTurn{Workstream: ws.ID, Name: ws.Name, Turn: "watch_" + o.ID, Asker: maker, Text: watchCheckText(o), Now: now, About: h.orgAbout(),
		Key: h.orgModelKey(), Dir: dir, Door: door,
		LeashWords: []string{o.Condition, string(lookArgs(o))},
		Step: func(kind, text, _ string, _ bool) {
			if kind == api.AgentEntryAgent {
				mu.Lock()
				answer = text
				mu.Unlock()
			}
		},
		Progress: func(usd float64, _ int) {
			if usd >= budget {
				cancel()
			}
		},
		CheckSpend: func(usd float64) error {
			switch {
			case h.overBudget(ws.ID, usd):
				return errors.New("This workstream has spent its budget.")
			case h.checkProjectMonthlyCap(ws.ID, usd) != nil:
				return h.checkProjectMonthlyCap(ws.ID, usd)
			}
			return h.checkOrgMonthlyCap(usd)
		}}
	if h.config.WorkstreamAgentModel != nil {
		// The cap is held by the model's own spend guard, which prices the
		// model it is told; the progress cut below holds it either way.
		if model, _ := roles.SplitEffort(h.config.WorkstreamAgentModel(filepath.Join(dir, "profile"))); model != "" {
			run.Model, run.SpendCapUSD = model, budget
		}
	}
	guard.Go("factory workstream watch", func() {
		defer d.wg.Done()
		defer func() { _ = os.RemoveAll(dir) }()
		defer cancel()
		end, err := h.config.WorkstreamAgent(ctx, run)
		// The check is over before its judgment lands, so the next slot's
		// check is never passed over as busy by this one.
		watchChecks.Delete(key)
		if end.USD > 0 {
			h.postAgentSpend(run, end.USD)
		}
		mu.Lock()
		said := answer
		mu.Unlock()
		met, sure, detail := readWatchAnswer(said)
		if err != nil || !sure {
			return // couldn't check: what the watch had seen stands
		}
		h.landWatchCheck(ws, o.ID, met, detail)
	})
}

// landWatchCheck keeps a decided look of a watch, and its line when it spoke.
func (h *Handler) landWatchCheck(ws factory.OrgWorkstream, id string, met bool, detail string) {
	now := h.clock()
	var out factory.WorkstreamOrder
	var spoke bool
	if err := h.config.Store.EditWorkstreamOrders(func(ow store.OrderWrite) error {
		cur, err := ow.Order(ws.ID, id)
		if err != nil {
			return err
		}
		next := cur.Next
		out, spoke = cur.Looked(met, detail, now)
		if out.On {
			out.Next = next // the slot was moved on when the check started
		}
		return ow.Put(out, cur.Rev)
	}); err != nil {
		return
	}
	if spoke {
		h.recordAs(context.Background(), factory.NormalizeHandle(out.CreatedBy.ID), record.WorkstreamChanged, "automation ran", orgObjectWorkstream+ws.ID, out.Title)
	}
	h.publishWorkstreamPart(ws, api.PartOrders, out.ID, factory.NormalizeHandle(out.CreatedBy.ID), out.Rev, false)
	h.scheduleOrderTimer()
}

func lookArgs(o factory.WorkstreamOrder) json.RawMessage {
	if o.Look == nil {
		return nil
	}
	return o.Look.Args
}

// watchCheckText is what one check of o asks the agent.
func watchCheckText(o factory.WorkstreamOrder) string {
	how := "Decide how to look: the workstream's tasks, files and decisions, or the web."
	if o.Look != nil && o.Look.Tool != "" {
		how = "Look with " + o.Look.Tool
		if len(o.Look.Args) > 0 {
			how += " called with " + string(o.Look.Args)
		}
		how += "."
	}
	return "This is a check for a watch, not a conversation. Find out whether this is true now: " + o.Condition + "\n" + how +
		"\nOnly look: change nothing, write nothing, send nothing." +
		"\nAnswer with YES or NO alone on the first line (UNSURE when you cannot tell), then one or two lines of what you saw and where."
}

// readWatchAnswer reads a check's answer: met, sure, and what it saw.
func readWatchAnswer(text string) (met, sure bool, detail string) {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	switch strings.ToUpper(strings.Trim(strings.TrimSpace(first), ".:*")) {
	case "YES":
		return true, true, strings.TrimSpace(rest)
	case "NO":
		return false, true, strings.TrimSpace(rest)
	}
	return false, false, strings.TrimSpace(text)
}

// watchCheckDoor is the workstream as a watch's check sees it: read only.
// It reads through the maker's own door and refuses every write.
type watchCheckDoor struct{ d *agentDoor }

var errWatchReadsOnly = errors.New("a watch's check only looks; it changes nothing")

func (w *watchCheckDoor) Workstream(ctx context.Context) (factory.OrgWorkstream, error) {
	return w.d.Workstream(ctx)
}

func (w *watchCheckDoor) WritePage(context.Context, string, string, string) (string, error) {
	return "", errWatchReadsOnly
}

func (w *watchCheckDoor) Decide(context.Context, string) (string, error) {
	return "", errWatchReadsOnly
}

// Work answers the workstream's reading tools and refuses every other.
func (w *watchCheckDoor) Work(ctx context.Context, tool string, args json.RawMessage) (string, error) {
	switch tool {
	case "ws_tasks", "ws_files", "ws_file_read", "ws_decisions":
		return w.d.Work(ctx, tool, args)
	}
	return "", errWatchReadsOnly
}
