package serve

import (
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── REOPENING A PROJECT MARKED DONE ────────────────────────────────────────
//
// A project is marked done with a PATCH of its stage. On this server that is
// all it changes: its tasks, agents, automations, go-aheads and chats are left
// as they were, so reopening it changes the stage back and starts nothing.
//
// WHOEVER MAY MARK IT DONE MAY REOPEN IT: the check is the one a PATCH of the
// stage meets (patchAllowed), so the two can never drift apart. A space has no
// stage to change, an archived project is brought back first, and one that is
// not done is answered as it is.

// reopenWorkstream takes a workstream marked done back to the stage it was in
// before (api.FeatureOrgWorkstreamReopen), or to building when that was never
// kept.
func (h *Handler) reopenWorkstream(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if h.spaceRefused(w, ws) {
		return
	}
	done := api.WorkstreamDone
	stage := api.WorkstreamPatch{Stage: &done}
	if h.workstreamRefused(w, patchAllowed(v, ws, stage)) {
		return
	}
	now := h.clock().UTC()
	var before factory.OrgWorkstream
	saved, err := h.config.Store.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		cur, ok := all[ws.ID]
		if !ok {
			return nil, errWorkstreamGone
		}
		if err := patchAllowed(v, cur, stage); err != nil {
			return nil, err
		}
		if cur.ArchivedAt != nil {
			return nil, errWorkstreamArchived
		}
		before = cur
		if cur.Stage != api.WorkstreamDone {
			return nil, nil
		}
		cur.Stage, cur.DoneFrom, cur.UpdatedAt = reopenedStage(cur.DoneFrom), "", now
		all[cur.ID] = cur
		return []string{cur.ID}, nil
	})
	if h.workstreamRefused(w, err) {
		return
	}
	if saved[ws.ID].Rev != before.Rev {
		h.recordWorkstream(r, ws.ID, "reopened workstream", "")
		h.publishWorkstreams(api.EventWorkstreamChanged, h.orgActor(r), &before, saved[ws.ID])
	}
	h.writeWorkstream(w, r, http.StatusOK, saved[ws.ID], v)
}

// doneFrom is what a workstream whose stage becomes stage keeps of the stage
// it leaves: the stage it was in when it is marked done, what it already kept
// when it was done before, and nothing once it is not done.
func doneFrom(was factory.OrgWorkstream, stage string) string {
	switch {
	case stage != api.WorkstreamDone:
		return ""
	case was.Stage == api.WorkstreamDone:
		return was.DoneFrom
	default:
		return was.Stage
	}
}

// reopenedStage is the stage a reopened workstream goes back to: the one it
// kept, or building for one marked done before the stage was kept.
func reopenedStage(kept string) string {
	if kept == api.WorkstreamDone || !slices.Contains(factory.WorkstreamStages, kept) {
		return api.WorkstreamBuilding
	}
	return kept
}
