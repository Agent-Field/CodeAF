package serve

import (
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// JobWritten tells everyone who can see a job's workstream that the job's task
// moved, so an open task list reads it again instead of keeping a task that
// crashed, merged or got a question as it was. A job's task is read from the
// job (an overlay keeps only what people wrote on it), so no task write
// publishes this: the job's own write must.
//
// The service installs it as its store's write observer
// ([store.Store.ObserveWrites]). It runs after the item's lock is let go and
// must not block: it reads the job's workstream and appends one live event.
// A job outside every workstream, or in an archived one, tells nobody.
func (h *Handler) JobWritten(before, after factory.Item) {
	if after.ID <= 0 || h.config.Store == nil || !jobTaskMoved(before, after) {
		return
	}
	id := h.jobWorkstreamID(after)
	if id == "" || id == jobUnreadable {
		return
	}
	ws, ok, err := h.config.Store.Workstream(id)
	if err != nil || !ok || ws.ArchivedAt != nil {
		return
	}
	_ = h.publishWorkstreamPart(ws, api.PartTasks, factory.JobTaskID(after.ID), "", 0, false)
}

// jobTaskMoved says a job's write changes what its task shows: its state, or
// the question it waits on.
func jobTaskMoved(before, after factory.Item) bool {
	return factory.JobTaskStateChanged(before, after) || before.Question != after.Question || before.QKind != after.QKind
}
