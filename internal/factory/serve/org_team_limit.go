package serve

import (
	"errors"
	"math"
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) orgTeamLimitRoutes() {
	h.route("/v1/teams/{id}/limit", map[string]http.HandlerFunc{http.MethodGet: h.readOrgTeamLimit, http.MethodPut: h.setOrgTeamLimit})
}

// readOrgTeamLimit answers a team's weekly limit to its members and the
// operator; only the operator may change it.
func (h *Handler) readOrgTeamLimit(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator && !slices.Contains(team.Members, v.Handle) {
		h.fail(w, http.StatusForbidden, "only team members and the operator can read the team's limit")
		return
	}
	out, err := h.orgTeamLimit(team.ID)
	if !h.failed(w, err) {
		out.CanEdit = v.Operator
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) setOrgTeamLimit(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator {
		h.fail(w, http.StatusForbidden, "only the operator can set a team's limit")
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.OrgTeamLimitSet
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.WeekUSD != nil && (math.IsNaN(*body.WeekUSD) || math.IsInf(*body.WeekUSD, 0) || *body.WeekUSD <= 0) {
		h.fail(w, http.StatusUnprocessableEntity, "week_usd must be a positive amount, or null to clear it")
		return
	}
	clearPhase(w)
	_, err := h.config.Store.SetOrgTeamLimit(team.ID, revision, body.WeekUSD)
	if errors.Is(err, store.ErrOrgTeamLimitRevision) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	out, err := h.orgTeamLimit(team.ID)
	if !h.failed(w, err) {
		out.CanEdit = true
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) orgTeamLimit(team string) (factory.OrgTeamLimit, error) {
	usd, revision, err := h.config.Store.OrgTeamLimit(team)
	if err != nil {
		return factory.OrgTeamLimit{}, err
	}
	start := factory.OrgTeamWeekStart(h.clock())
	spent, err := h.config.Store.OrgTeamSpend(team, start, start.AddDate(0, 0, 7))
	if err != nil {
		return factory.OrgTeamLimit{}, err
	}
	return factory.OrgTeamLimit{Team: team, WeekUSD: usd, Revision: revision, Start: start.Format("2006-01-02T15:04:05Z07:00"), SpentUSD: spent}, nil
}

// teamOverLimit is whether the team that owns ws, with spent more from a run
// not yet posted, has reached its weekly limit. A project a person owns, or
// a team with no limit, has none.
func (h *Handler) teamOverLimit(ws factory.OrgWorkstream, spent float64) bool {
	if ws.Owner.Kind != "team" || ws.Owner.ID == "" {
		return false
	}
	usd, _, err := h.config.Store.OrgTeamLimit(ws.Owner.ID)
	if err != nil || usd == nil {
		return false
	}
	start := factory.OrgTeamWeekStart(h.clock())
	week, err := h.config.Store.OrgTeamSpend(ws.Owner.ID, start, start.AddDate(0, 0, 7))
	if err != nil {
		return false
	}
	return week+spent >= *usd
}
