package serve

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

//	GET /v1/teams/{id}/rules   team members and the operator
//	PUT /v1/teams/{id}/rules   the operator, If-Match the revision read
//
// A team's monthly limit and Library collection. The repository a team may
// use is its resource policy (/v1/teams/{id}/resources, "repos").

var errTeamMonthlyCap = errors.New("This team has reached its monthly spending limit.")

// orgTeamRulesReply is the rules with what the team spent this UTC month.
type orgTeamRulesReply struct {
	Team string `json:"team"`
	factory.OrgTeamRules
	MonthSpentUSD float64 `json:"month_spent_usd"`
	CanEdit       bool    `json:"can_edit"`
}

type orgTeamRulesSet struct {
	MonthlyLimitUSD   *float64 `json:"monthly_limit_usd"`
	LibraryCollection string   `json:"library_collection"`
}

func (h *Handler) orgTeamRulesRoutes() {
	h.route("/v1/teams/{id}/rules", map[string]http.HandlerFunc{http.MethodGet: h.orgTeamRulesRead, http.MethodPut: h.orgTeamRulesWrite})
}

func (h *Handler) orgTeamRulesReply(v Viewer, team string, rules factory.OrgTeamRules) (orgTeamRulesReply, error) {
	spent, err := h.teamMonthlySpend(team, h.clock().UTC())
	return orgTeamRulesReply{Team: team, OrgTeamRules: rules, MonthSpentUSD: spent, CanEdit: v.Operator}, err
}

func (h *Handler) orgTeamRulesRead(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator && !slices.Contains(team.Members, v.Handle) {
		h.fail(w, http.StatusForbidden, "only team members and the operator can read team rules")
		return
	}
	all, err := h.config.Store.OrgTeamRules()
	if h.failed(w, err) {
		return
	}
	out, err := h.orgTeamRulesReply(v, team.ID, all[team.ID])
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) orgTeamRulesWrite(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator {
		h.fail(w, http.StatusForbidden, "only the operator can change team rules")
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body orgTeamRulesSet
	if !h.decode(w, r, &body, false) {
		return
	}
	if l := body.MonthlyLimitUSD; l != nil && (!(*l >= 0) || *l > factory.BudgetMostUSD || math.IsInf(*l, 0)) {
		h.fail(w, http.StatusUnprocessableEntity, "the monthly limit is a number of dollars, zero or more and at most 10000")
		return
	}
	collection := strings.TrimSpace(body.LibraryCollection)
	if collection != "" {
		lib, err := h.config.Store.OrgLibrary()
		if h.failed(w, err) {
			return
		}
		found := false
		for _, p := range lib.Published() {
			if len(p.Folder) > 0 && p.Folder[0] == collection {
				found = true
				break
			}
		}
		if !found {
			h.fail(w, http.StatusUnprocessableEntity, "choose a Library collection that has pages")
			return
		}
	}
	saved, err := h.config.Store.SetOrgTeamRules(team.ID, revision, factory.OrgTeamRules{
		MonthlyLimitUSD: body.MonthlyLimitUSD, LibraryCollection: collection, SetBy: v.Handle, SetAt: h.clock().UTC(),
	})
	if errors.Is(err, store.ErrOrgTeamRulesRevision) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	out, err := h.orgTeamRulesReply(v, team.ID, saved)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, out)
	}
}

// teamMonthlySpend sums the UTC-month spend of every project team owns,
// counted the way each project's own limit counts it.
func (h *Handler) teamMonthlySpend(team string, now time.Time) (float64, error) {
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return 0, err
	}
	total := 0.0
	for _, ws := range all {
		if ws.Owner.Kind != factory.ShareToTeam || ws.Owner.ID != team {
			continue
		}
		spent, err := h.projectMonthlySpend(ws, now)
		if err != nil {
			return 0, err
		}
		total += spent
	}
	return total, nil
}

// checkTeamMonthlyCap refuses new paid work in a team-owned project once the
// team's month has reached its limit.
func (h *Handler) checkTeamMonthlyCap(ws factory.OrgWorkstream, pending float64) error {
	if ws.Owner.Kind != factory.ShareToTeam {
		return nil
	}
	all, err := h.config.Store.OrgTeamRules()
	if err != nil {
		return err
	}
	limit := all[ws.Owner.ID].MonthlyLimitUSD
	if limit == nil {
		return nil
	}
	spent, err := h.teamMonthlySpend(ws.Owner.ID, h.clock().UTC())
	if err != nil {
		return err
	}
	if spent+pending >= *limit {
		return errTeamMonthlyCap
	}
	return nil
}

// teamLibraryCollection is the collection a project's agents are fenced to,
// "" when its team binds none or it is not team-owned.
func (h *Handler) teamLibraryCollection(workstream string) string {
	ws, found, err := h.config.Store.Workstream(workstream)
	if err != nil || !found || ws.Owner.Kind != factory.ShareToTeam {
		return ""
	}
	all, err := h.config.Store.OrgTeamRules()
	if err != nil {
		return ""
	}
	return all[ws.Owner.ID].LibraryCollection
}

// inCollection keeps only lib's pages filed in collection.
func inCollection(lib factory.OrgLibrary, collection string) factory.OrgLibrary {
	if collection == "" {
		return lib
	}
	out := factory.OrgLibrary{}
	for id, p := range lib {
		if len(p.Folder) > 0 && p.Folder[0] == collection {
			out[id] = p
		}
	}
	return out
}
