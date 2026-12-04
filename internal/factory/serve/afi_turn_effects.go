package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/docs"
	"github.com/Agent-Field/codeaf/internal/factory/store"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errTurnUndoUnavailable = errors.New("This creation can no longer be undone")

func (h *Handler) afiTurnEffects(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, v wsViewer) ([]store.TurnReceipt, bool) {
	if _, agent := agentCallOf(r); v.Handle == "" || v.Agent != nil || agent {
		h.fail(w, http.StatusForbidden, "Turn receipts need a signed-in person")
		return nil, false
	}
	chat, ok := h.turnChatOf(w, ws, v.Handle, r.URL.Query().Get("chat"))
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
	return receipts, true
}

func (h *Handler) getAfiTurnEffects(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	receipts, ok := h.afiTurnEffects(w, r, ws, v)
	if !ok {
		return
	}
	canWrite := v.canWrite(ws) && ws.ArchivedAt == nil
	effects := make([]api.TurnEffect, 0, len(receipts))
	for _, receipt := range receipts {
		effect := api.TurnEffect{Kind: receipt.Kind, ID: receipt.ID, Rev: receipt.Rev, UndoUntil: receipt.UndoUntil, Actions: []string{}}
		if target := receipt.External; target != nil {
			effect.Provider, effect.ObjectID = target.Provider, target.ObjectID
			if !canWrite {
				effect.UndoUnavailableReason = errTurnUndoUnavailable.Error()
			} else if err := h.undoAfiExternal(r, ws, v.Handle, receipt, false); err != nil {
				_, effect.UndoUnavailableReason = externalUndoOutcome(err)
			} else {
				effect.Actions = append(effect.Actions, "undo")
			}
		}
		effects = append(effects, effect)
	}
	if canWrite {
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if h.failed(w, err) {
			return
		}
		var files map[string]factory.WorkstreamFile
		if slices.ContainsFunc(effects, func(e api.TurnEffect) bool { return turnFileCanUndo(e.Kind) }) {
			files, err = h.config.Store.WorkstreamFiles(ws.ID)
			if h.failed(w, err) {
				return
			}
		}
		for i := range effects {
			e := &effects[i]
			if !h.clock().Before(e.UndoUntil) {
				continue
			}
			task, isTask := findTask(tasks, e.ID)
			file, isFile := files[e.ID]
			if e.Kind == "task" && isTask && task.Rev == e.Rev && undoableTurnTask(task, tasks) &&
				factory.MayStop(task, taskActor(v, ws)) {
				e.Actions = append(e.Actions, "undo")
			}
			if e.Kind == factory.FileDocument && h.undoAfiDocument(r, ws, v, *e, false) == nil {
				e.Actions = append(e.Actions, "undo")
			}
			if (e.Kind == "project" || e.Kind == "order") && h.undoAfiProjectOrOrder(r, ws, v, *e, false) == nil {
				e.Actions = append(e.Actions, "undo")
			}
			if turnFileCanUndo(e.Kind) && isFile && file.Rev == e.Rev && undoableTurnFile(file, files, tasks) {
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
	receipts, ok := h.afiTurnEffects(w, r, ws, v)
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
	byID := make(map[string]store.TurnReceipt, len(receipts))
	for _, effect := range receipts {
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
		case effect.External != nil:
			outcome.Status, outcome.Message = externalUndoOutcome(h.undoAfiExternal(r, ws, v.Handle, effect, true))
		case effect.Kind == "project" || effect.Kind == "order":
			e := api.TurnEffect{Kind: effect.Kind, ID: effect.ID, Rev: effect.Rev, UndoUntil: effect.UndoUntil}
			err := h.undoAfiProjectOrOrder(r, ws, v, e, true)
			switch {
			case err == nil:
				outcome.Status = http.StatusOK
			case errors.Is(err, store.ErrFileGone), errors.Is(err, store.ErrWorkstreamOrderGone):
				outcome.Status, outcome.Message = http.StatusNotFound, err.Error()
			case errors.Is(err, store.ErrTaskStale), errors.Is(err, store.ErrWorkstreamOrderChanged), errors.Is(err, docs.ErrAhead):
				outcome.Status, outcome.Message = http.StatusPreconditionFailed, "The creation has changed"
			case errors.Is(err, store.ErrTurnDocumentInUse), errors.Is(err, store.ErrTurnDocumentExpired):
				outcome.Status, outcome.Message = http.StatusConflict, errTurnUndoUnavailable.Error()
			default:
				outcome.Status, outcome.Message = http.StatusInternalServerError, "Could not undo the creation"
			}
		case effect.Kind == factory.FileDocument:
			e := api.TurnEffect{Kind: effect.Kind, ID: effect.ID, Rev: effect.Rev, UndoUntil: effect.UndoUntil}
			err := h.undoAfiDocument(r, ws, v, e, true)
			switch {
			case err == nil:
				outcome.Status = http.StatusOK
			case errors.Is(err, store.ErrFileGone):
				outcome.Status, outcome.Message = http.StatusNotFound, err.Error()
			case errors.Is(err, store.ErrFileStale), errors.Is(err, docs.ErrAhead):
				outcome.Status, outcome.Message = http.StatusPreconditionFailed, "The document changed after creation"
			case errors.Is(err, store.ErrTurnDocumentInUse), errors.Is(err, store.ErrTurnDocumentExpired):
				outcome.Status, outcome.Message = http.StatusConflict, err.Error()
			default:
				outcome.Status, outcome.Message = http.StatusInternalServerError, "Could not undo the document"
			}
		case effect.Kind != "task" && !turnFileCanUndo(effect.Kind):
			outcome.Status, outcome.Message = http.StatusConflict, errTurnUndoUnavailable.Error()
		default:
			req := r.Clone(r.Context())
			req.SetPathValue("tid", obj.ID)
			req.Header.Set("If-Match", strconv.Itoa(effect.Rev))
			response := httptest.NewRecorder()
			if effect.Kind == "task" {
				h.deleteWorkstreamTaskBefore(response, req, effect.UndoUntil)
			} else {
				req.SetPathValue("fid", obj.ID)
				h.deleteWorkstreamFileBefore(response, req, effect.Rev, effect.UndoUntil)
			}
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

func turnFileCanUndo(kind string) bool {
	return kind == factory.FileLink || kind == factory.FileFolder
}

func undoableTurnFile(f factory.WorkstreamFile, files map[string]factory.WorkstreamFile, tasks []factory.WorkstreamTask) bool {
	if !turnFileCanUndo(f.Kind) || f.DeletedAt != nil || len(f.UsedBy) != 0 || f.FromTask != "" {
		return false
	}
	for _, file := range files {
		if file.DeletedAt == nil && file.Folder == f.ID {
			return false
		}
	}
	for _, task := range tasks {
		if slices.ContainsFunc(task.Results, func(result factory.TaskResult) bool { return result.FileID == f.ID }) {
			return false
		}
	}
	return true
}

func (h *Handler) undoAfiDocument(r *http.Request, ws factory.OrgWorkstream, v wsViewer, effect api.TurnEffect, apply bool) error {
	st := h.config.Store
	page, err := st.TurnDocumentPage(ws.ID, effect.ID)
	if err != nil {
		return err
	}
	journal, err := h.docStore()
	if err != nil {
		return err
	}
	var saved factory.OrgWorkstream
	err = journal.WithHead("ws/"+ws.ID+"/page/"+page, 0, func() error {
		saved, err = st.UndoTurnDocument(ws.ID, effect.ID, page, effect.Rev, effect.UndoUntil, h.clock,
			func(current factory.OrgWorkstream) bool { return v.canWrite(current) && current.ArchivedAt == nil }, apply)
		return err
	})
	if err == nil && apply {
		h.recordWorkstream(r, ws.ID, "undid document creation", effect.ID)
		h.publishWorkstreamPart(saved, api.PartPage, page, v.Handle, 0, true)
		h.publishWorkstreamPart(saved, api.PartFiles, effect.ID, v.Handle, effect.Rev+1, true)
	}
	return err
}
