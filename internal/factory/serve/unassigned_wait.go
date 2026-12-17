package serve

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// presentUnassignedWait explains why a queued job with nobody on it waits on
// a team organization. Every job there runs as the person it belongs to: the
// server runner takes only jobs that have a person (lease.eligible), and
// consent clears every team worker's TakesUnassigned, so no runner ever takes
// one with nobody on it. Without these words the job sat under the ordinary
// "Waiting to start" and its Jobs at once hint, which can never start it.
// The words name no runner, machine, slot or heartbeat, so every reader who
// can see the job may read them.
func (h *Handler) presentUnassignedWait(job *api.Job) {
	if h.mode() != api.FactoryTeam || job.State != api.StateQueued || job.Held ||
		strings.TrimSpace(job.AssignedTo) != "" || strings.TrimSpace(job.RunOn) != "" ||
		job.StatePresentation.Kind == api.WaitingForComputer {
		return
	}
	job.StatePresentation = api.StatePresentation{
		Kind:   api.WaitingForAssignee,
		Title:  api.WaitingForAssigneeTitle,
		Detail: api.WaitingForAssigneeDetail,
	}
}
