package serve

import (
	"errors"
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var errLeadNotMember = errors.New("a team's lead is one of its members; add them to the team first")

// setTeamLead names a team's lead (PUT /v1/teams/{id}/lead {lead}): the
// operator only, as for every team write, and only one of the team's members.
// "" names none.
func (h *Handler) setTeamLead(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) || !h.requireOperator(w, r) {
		return
	}
	var body api.TeamLead
	if !h.decode(w, r, &body, false) {
		return
	}
	lead := factory.NormalizeHandle(body.Lead)
	if lead != "" && !personHandle.MatchString(lead) {
		h.fail(w, http.StatusUnprocessableEntity, "lead must be a person's handle, or \"\" for none")
		return
	}
	id := r.PathValue("id")
	saved, err := h.changeTeam(id, func(_ []store.Team, t *store.Team) error {
		if lead != "" && !slices.Contains(t.Members, lead) {
			return errLeadNotMember
		}
		t.Lead = lead
		return nil
	})
	if errors.Is(err, errLeadNotMember) {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if h.teamFailed(w, err) {
		return
	}
	detail := "no lead"
	if lead != "" {
		detail = "@" + lead
	}
	h.recordTeam(r, id, "named team lead", detail)
	h.teamChanged(r, id)
	h.write(w, http.StatusOK, saved)
}

// leavesLead takes handle off t's lead when they no longer belong to it.
func leavesLead(t *store.Team, handle string) {
	if t.Lead == handle {
		t.Lead = ""
	}
}
