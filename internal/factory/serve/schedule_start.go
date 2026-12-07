package serve

import (
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ScheduleStartVerb is POST /v1/jobs/{id}/schedule_start: a person's start of
// a Backlog job made in advance ([factory.ScheduledStart]). Only who may
// start the job sets it (the job's person, or anyone while it has none); the
// go-ahead pass starts it when it is due, as theirs, once
// (intake.Intake.GoAheads). A body without `at` takes it off.
const ScheduleStartVerb = "schedule_start"

func (h *Handler) scheduleStart(w http.ResponseWriter, r *http.Request, it factory.Item) {
	var body struct {
		At     *time.Time  `json:"at,omitempty"`
		Label  string      `json:"label,omitempty"`
		Expect *api.Expect `json:"expect,omitempty"`
	}
	if !h.decode(w, r, &body, false) || !h.fresh(w, r, it, ScheduleStartVerb, body.Expect) {
		return
	}
	who, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	who = factory.NormalizeHandle(who)
	if who == "" {
		h.fail(w, 422, "a scheduled start requires a login")
		return
	}
	var next *factory.ScheduledStart
	if body.At != nil {
		if factory.JobState(it) != "backlog" || factory.EverRan(it) || factory.StoppedByPerson(it) {
			h.refuse(w, http.StatusConflict, "Only a Backlog job that never ran can be scheduled to start.", "conflict", "", nil, factory.JobState(it))
			return
		}
		now := h.clock()
		label, err := factory.CheckScheduledStart(*body.At, body.Label, now)
		if err != nil {
			h.fail(w, 422, err.Error())
			return
		}
		next = &factory.ScheduledStart{At: body.At.UTC(), Label: label, By: who, SetAt: now.UTC()}
	}
	h.finish(w, h.config.Store.Update(it.ID, func(cur *factory.Item) error {
		cur.ScheduledStart = next
		return nil
	}))
}
