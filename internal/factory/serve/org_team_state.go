package serve

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) orgTeamStateRoutes() {
	h.orgTeamCollectionRoutes()
	h.orgTeamLimitRoutes()
	h.route("/v1/teams/{id}/resources", map[string]http.HandlerFunc{http.MethodGet: h.orgTeamResourcesRead, http.MethodPut: h.orgTeamResourcesWrite})
	h.orgTeamRulesRoutes()
	h.route("/v1/teams/{id}/follow", map[string]http.HandlerFunc{http.MethodGet: h.readOrgTeamFollow, http.MethodPut: h.setOrgTeamFollow})
	h.read("/v1/teams/{id}/spend", h.readOrgTeamSpend)
	h.read("/v1/teams/{id}/suggested-projects", h.readTeamSuggestedProjects)
}

func (h *Handler) orgTeamStateTarget(w http.ResponseWriter, r *http.Request) (Viewer, store.Team, bool) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return v, store.Team{}, false
	}
	teams, err := h.config.Store.Teams()
	if h.failed(w, err) {
		return v, store.Team{}, false
	}
	id := r.PathValue("id")
	for _, team := range teams {
		if team.ID == id {
			return v, team, true
		}
	}
	h.fail(w, http.StatusNotFound, errTeamNotFound.Error())
	return v, store.Team{}, false
}

func (h *Handler) readOrgTeamFollow(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	out, err := h.config.Store.OrgTeamFollow(team.ID, v.Handle)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) setOrgTeamFollow(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		Following *bool `json:"following"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Following == nil {
		h.fail(w, http.StatusUnprocessableEntity, "following must be true or false")
		return
	}
	clearPhase(w)
	out, err := h.config.Store.SetOrgTeamFollow(team.ID, v.Handle, revision, *body.Following)
	if errors.Is(err, store.ErrOrgTeamFollowRevision) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, out)
	}
}

func (h *Handler) readOrgTeamSpend(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator && !slices.Contains(team.Members, v.Handle) {
		h.fail(w, http.StatusForbidden, "only team members and the operator can read attributed spend")
		return
	}
	query := r.URL.Query()
	tz := query.Get("tz")
	if tz == "" {
		tz = "UTC"
	}
	zone, err := time.LoadLocation(tz)
	if err != nil || tz == "Local" {
		h.fail(w, http.StatusUnprocessableEntity, "tz must be an IANA time zone")
		return
	}
	now := h.clock().In(zone)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone).AddDate(0, 0, -(int(now.Weekday())+6)%7)
	if week := query.Get("week"); week != "" {
		start, err = time.ParseInLocation(time.DateOnly, week, zone)
		if err != nil || start.Weekday() != time.Monday {
			h.fail(w, http.StatusUnprocessableEntity, "week must be the local Monday date")
			return
		}
	}
	end := start.AddDate(0, 0, 7)
	usd, err := h.config.Store.OrgTeamSpend(team.ID, start, end)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, factory.OrgTeamSpend{Team: team.ID, Start: start.Format(time.RFC3339), End: end.Format(time.RFC3339), TimeZone: tz, Currency: "USD", USD: usd})
	}
}
