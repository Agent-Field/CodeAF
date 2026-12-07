package serve

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var (
	ErrAfiExternalUndoUnavailable = errors.New("This provider cannot undo the creation")
	ErrAfiExternalUndoExpired     = errors.New("The undo deadline has passed")
	ErrAfiExternalStale           = errors.New("The external object changed after creation")
	ErrAfiExternalGone            = errors.New("The external object no longer exists")
)

type AfiExternalCreation = store.TurnExternalObject

// AfiExternalCreationRecorder is available to trusted provider tools on the
// private-turn door. Call it only on a successful creation, passing the
// immutable ID and original provider revision returned by that creation.
type AfiExternalCreationRecorder interface {
	RecordExternalCreation(context.Context, AfiExternalCreation) (receiptID string, err error)
}

type AfiExternalUndo struct {
	AfiExternalCreation
	Project, Viewer string
	UndoUntil       time.Time
}

// AfiExternalUndoer uses the viewer's current permissions on the original
// connection. DeleteIfUnchanged must make deletion conditional on the
// provider revision in the same provider operation and refuse to send after
// UndoUntil. A prior read followed by unconditional deletion is unsafe.
type AfiExternalUndoer interface {
	CheckUndo(context.Context, AfiExternalUndo) error
	DeleteIfUnchanged(context.Context, AfiExternalUndo) error
}

func (d *agentDoor) RecordExternalCreation(_ context.Context, object AfiExternalCreation) (string, error) {
	if !d.PrivateAfiCreation() {
		return "", errors.New("External creation receipts need a private Afi project conversation")
	}
	if strings.TrimSpace(object.Provider) == "" || strings.TrimSpace(object.ConnectionID) == "" || strings.TrimSpace(object.ObjectID) == "" {
		return "", errors.New("External creation receipts need a provider, connection, and object ID")
	}
	// An unversioned object still has a receipt. Eventual delete support is
	// insufficient without the creation's original conditional-write token.
	object.SupportsUndo = object.SupportsUndo && object.ProviderRevision != ""
	return d.h.config.Store.RecordTurnExternalObject(store.TurnCreation{
		WS: d.id, Person: factory.NormalizeHandle(d.asker), Chat: d.chat, Turn: d.turn,
		ID: d.h.newTaskID("external_")(), Deadline: d.h.clock().Add(30 * time.Second),
	}, object)
}

func (h *Handler) undoAfiExternal(r *http.Request, ws factory.OrgWorkstream, person string, receipt store.TurnReceipt, apply bool) error {
	target := receipt.External
	remaining := receipt.UndoUntil.Sub(h.clock())
	if remaining <= 0 {
		return ErrAfiExternalUndoExpired
	}
	adapter := h.config.AfiExternalUndoers[target.Provider]
	if !target.SupportsUndo || adapter == nil {
		return ErrAfiExternalUndoUnavailable
	}
	current, found, err := h.config.Store.Workstream(ws.ID)
	if err != nil {
		return err
	}
	viewer, err := h.wsViewer(r)
	if err != nil {
		return err
	}
	if !found || current.ArchivedAt != nil || viewer.Handle != person || !viewer.canWrite(current) {
		return ErrAfiExternalUndoUnavailable
	}
	remaining = receipt.UndoUntil.Sub(h.clock())
	if remaining <= 0 {
		return ErrAfiExternalUndoExpired
	}
	ctx, cancel := context.WithTimeout(r.Context(), remaining)
	defer cancel()
	undo := AfiExternalUndo{AfiExternalCreation: *target, Project: ws.ID, Viewer: person, UndoUntil: receipt.UndoUntil}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !apply {
		err = adapter.CheckUndo(ctx, undo)
	} else {
		err = adapter.DeleteIfUnchanged(ctx, undo)
	}
	if err != nil {
		if !h.clock().Before(receipt.UndoUntil) {
			return ErrAfiExternalUndoExpired
		}
		return err
	}
	if !apply {
		return nil
	}
	h.recordWorkstream(r, ws.ID, "undid external creation", receipt.ID)
	return nil
}

func externalUndoOutcome(err error) (int, string) {
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.Is(err, ErrAfiExternalGone):
		return http.StatusNotFound, ErrAfiExternalGone.Error()
	case errors.Is(err, ErrAfiExternalStale):
		return http.StatusPreconditionFailed, ErrAfiExternalStale.Error()
	case errors.Is(err, ErrAfiExternalUndoExpired):
		return http.StatusConflict, ErrAfiExternalUndoExpired.Error()
	case errors.Is(err, ErrAfiExternalUndoUnavailable):
		return http.StatusConflict, ErrAfiExternalUndoUnavailable.Error()
	default:
		return http.StatusBadGateway, "Could not undo the external creation"
	}
}
