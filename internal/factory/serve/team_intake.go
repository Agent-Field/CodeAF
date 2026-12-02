package serve

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── A TEAM'S INTAKE ──
//
// A team may take requests: they land in one open workstream the team owns,
// owned by the member the operator named to receive them (else that
// workstream's own owner of incoming work). Sending one is a request into
// that workstream, with every one of its rules: a workstream the sender may
// not request into stays closed to them through the team too.

var (
	errIntakeNotTeams   = errors.New("a team's intake is an open workstream the team owns")
	errIntakeNotMember  = errors.New("a team's requests go to one of its members")
	errTeamTakesNothing = errors.New("this team takes no requests")
)

// teamIntakeWorkstream is ws when it can be team id's intake.
func teamIntakeWorkstream(ws factory.OrgWorkstream, id string) bool {
	return ws.ArchivedAt == nil && !ws.Space && ws.Owner.Kind == api.OwnerTeam && ws.Owner.ID == id
}

// errNotTeamLead is a team's intake set by someone neither the operator nor
// that team's lead.
var errNotTeamLead = errors.New("only the operator or this team's lead can set its intake")

// teamLeadCaller is the signed-in person a lead's grant can belong to, or ""
// for anyone else: an agent, a worker, or a session with no person.
func (h *Handler) teamLeadCaller(r *http.Request) string {
	if _, ok := agentCallOf(r); ok || r.Context().Value(workerKey{}) != nil || h.profileless(r) {
		return ""
	}
	who, err := h.callerHandle(r)
	if err != nil {
		return ""
	}
	return factory.NormalizeHandle(who)
}

// setTeamIntake names where a team's requests land, or none with an empty
// workstream. The operator sets any team's; a team's lead sets their own
// team's and nothing else about it (hello org_team_intake_lead). Naming no
// lead takes that back, and the lead is checked again as the change saves.
func (h *Handler) setTeamIntake(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	id := r.PathValue("id")
	operator := h.isOperator(r)
	lead := ""
	if !operator {
		lead = h.teamLeadCaller(r)
		teams, err := h.config.Store.Teams()
		if h.failed(w, err) {
			return
		}
		at := slices.IndexFunc(teams, func(t store.Team) bool { return t.ID == id })
		if lead == "" || at < 0 || teams[at].Lead != lead {
			h.fail(w, http.StatusForbidden, errNotTeamLead.Error())
			return
		}
	}
	var body api.TeamIntake
	if !h.decode(w, r, &body, false) {
		return
	}
	wsID := strings.TrimSpace(body.Workstream)
	receiver := factory.NormalizeHandle(body.Receiver)
	if wsID != "" {
		ws, ok, err := h.config.Store.Workstream(wsID)
		if h.failed(w, err) {
			return
		}
		if !ok || !teamIntakeWorkstream(ws, id) {
			h.fail(w, http.StatusUnprocessableEntity, errIntakeNotTeams.Error())
			return
		}
	}
	saved, err := h.changeTeam(id, func(_ []store.Team, t *store.Team) error {
		if !operator && t.Lead != lead {
			return errNotTeamLead
		}
		if wsID == "" {
			t.Intake = nil
			return nil
		}
		if receiver != "" && !slices.Contains(t.Members, receiver) {
			return errIntakeNotMember
		}
		t.Intake = &store.TeamIntake{Workstream: wsID, Receiver: receiver}
		return nil
	})
	if errors.Is(err, errIntakeNotMember) {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, errNotTeamLead) {
		h.fail(w, http.StatusForbidden, err.Error())
		return
	}
	if h.teamFailed(w, err) {
		return
	}
	if operator {
		h.recordTeam(r, id, "set team intake", wsID)
	} else {
		h.recordTeamByLead(r, id, "set team intake", wsID, lead)
	}
	h.teamChanged(r, id)
	h.write(w, http.StatusOK, saved)
}

// requestIntoTeam sends a request to a team: into its intake workstream,
// owned by its receiver.
func (h *Handler) requestIntoTeam(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	teams, err := h.config.Store.Teams()
	if h.failed(w, err) {
		return
	}
	id := r.PathValue("id")
	at := slices.IndexFunc(teams, func(t store.Team) bool { return t.ID == id })
	if at < 0 {
		h.fail(w, http.StatusNotFound, "there is no such team")
		return
	}
	team := teams[at]
	if team.Intake == nil {
		h.fail(w, http.StatusConflict, errTeamTakesNothing.Error())
		return
	}
	ws, ok, err := h.config.Store.Workstream(team.Intake.Workstream)
	if h.failed(w, err) {
		return
	}
	// The workstream may have moved or closed since: then the team takes
	// nothing until the operator names another.
	if !ok || !teamIntakeWorkstream(ws, id) {
		h.fail(w, http.StatusConflict, errTeamTakesNothing.Error())
		return
	}
	if !requestableBy(v, ws) {
		h.fail(w, http.StatusNotFound, errWorkstreamGone.Error())
		return
	}
	var receiver *factory.TaskOwner
	if team.Intake.Receiver != "" && slices.Contains(team.Members, team.Intake.Receiver) {
		receiver = &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: team.Intake.Receiver}
	}
	h.sendRequest(w, r, v, ws, receiver)
}

// nameTeamRequests sets each job's team_request team_name from ONE read of
// the organization's teams, whatever the list's length, and only when some
// job carries a team request. Team names are already readable by every
// member (GET /v1/teams), so a row reveals nothing its caller could not read.
// Teams that cannot be read leave the names absent; the read still answers.
func (h *Handler) nameTeamRequests(jobs []api.Job) {
	if h.config.Store == nil || !slices.ContainsFunc(jobs, func(j api.Job) bool { return j.TeamRequest != nil }) {
		return
	}
	teams, err := h.config.Store.Teams()
	if err != nil {
		return
	}
	names := make(map[string]string, len(teams))
	for _, t := range teams {
		names[t.ID] = t.Name
	}
	api.NameTeamRequests(jobs, names)
}
