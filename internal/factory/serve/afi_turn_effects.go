package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errTurnUndoUnavailable = errors.New("This creation can no longer be undone")

func (h *Handler) afiTurnEffects(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer) ([]api.TurnEffect, bool) {
	if _, agent := agentCallOf(r); v.Handle == "" || v.Agent != nil || agent {
		h.fail(w, http.StatusForbidden, "Turn receipts need a signed-in person")
		return nil, false
	}
	chat, ok := h.chatOf(w, ws, v.Handle, r.URL.Query().Get("chat"))
	if !ok {
		return nil, false
	}
	receipts, err := h.config.Store.TurnEffects(ws.ID, v.Handle, chat, r.PathValue("turn"))
	if h.failed(w, err) {
		return nil, false
	}
	if len(receipts) == 0 {
		h.fail(w, http.StatusNotFound, "No effects recorded for this turn")
		return nil, false
	}
	effects := make([]api.TurnEffect, 0, len(receipts))
	for _, receipt := range receipts {
		effects = append(effects, api.TurnEffect{Kind: receipt.Kind, ID: receipt.ID, Rev: receipt.Rev, UndoUntil: receipt.UndoUntil, Actions: []string{}})
	}
	return effects, true
}

func (h *Handler) getAfiTurnEffects(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	effects, ok := h.afiTurnEffects(w, r, ws, v)
	if !ok {
		return
	}
	if v.canWrite(ws) && ws.ArchivedAt == nil {
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if h.failed(w, err) {
			return
		}
		for i := range effects {
			e := &effects[i]
			task, found := findTask(tasks, e.ID)
			if e.Kind == "task" && found && task.Rev == e.Rev && undoableTurnTask(task, tasks) &&
				factory.MayStop(task, taskActor(v, ws)) && h.clock().Before(e.UndoUntil) {
				e.Actions = append(e.Actions, "undo")
			}
		}
	}
	h.write(w, http.StatusOK, api.TurnEffects{Effects: effects})
}

func (h *Handler) undoAfiTurn(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	effects, ok := h.afiTurnEffects(w, r, ws, v)
	if !ok {
		return
	}
	var body api.TurnUndo
	if !h.decode(w, r, &body, false) {
		return
	}
	if len(body.Objects) == 0 || len(body.Objects) > factory.TasksMost {
		h.fail(w, http.StatusBadRequest, "Specify the creations to undo")
		return
	}
	byID := make(map[string]api.TurnEffect, len(effects))
	for _, effect := range effects {
		byID[effect.ID] = effect
	}
	result := api.TurnUndoResult{Outcomes: make([]api.TurnUndoOutcome, 0, len(body.Objects))}
	for _, obj := range body.Objects {
		effect, found := byID[obj.ID]
		outcome := api.TurnUndoOutcome{ID: obj.ID}
		switch {
		case !found:
			outcome.Status, outcome.Message = http.StatusNotFound, "No receipt for this creation"
		case obj.Rev == nil || *obj.Rev != effect.Rev:
			outcome.Status, outcome.Message = http.StatusPreconditionFailed, "Expected the creation revision"
		case !h.clock().Before(effect.UndoUntil):
			outcome.Status, outcome.Message = http.StatusConflict, "The undo deadline has passed"
		case effect.Kind != "task":
			outcome.Status, outcome.Message = http.StatusConflict, errTurnUndoUnavailable.Error()
		default:
			req := r.Clone(r.Context())
			req.SetPathValue("tid", obj.ID)
			req.Header.Set("If-Match", strconv.Itoa(effect.Rev))
			response := httptest.NewRecorder()
			h.deleteWorkstreamTaskBefore(response, req, effect.UndoUntil)
			outcome.Status = response.Code
			if response.Code != http.StatusOK {
				var problem struct{ Error string }
				if json.Unmarshal(response.Body.Bytes(), &problem) == nil {
					outcome.Message = problem.Error
				}
			}
		}
		result.Outcomes = append(result.Outcomes, outcome)
	}
	h.write(w, http.StatusOK, result)
}

func undoableTurnTask(t factory.WorkstreamTask, all []factory.WorkstreamTask) bool {
	return t.State == factory.TaskUpNext && !slices.ContainsFunc(all, func(other factory.WorkstreamTask) bool {
		return slices.Contains(other.WaitingOn, t.ID)
	})
}
