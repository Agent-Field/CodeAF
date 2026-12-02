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
	errTeamNoReviewer   = errors.New("this team reviews its requests and has no lead or receiver to review them")
)

// teamHold is a team review's hold on a request: the team's name and who
// reviews it.
type teamHold struct {
	team     string
	reviewer factory.PersonRef
}

// teamReviewer is who reviews a team's requests: its lead, else its
// receiver, else the intake workstream's own person owner of incoming work.
func teamReviewer(team store.Team, ws factory.OrgWorkstream) string {
	for _, who := range []string{team.Lead, team.Intake.Receiver} {
		if who != "" && slices.Contains(team.Members, who) {
			return who
		}
	}
	if o := taskDefaultOwner(ws); o.Kind == factory.TaskOwnerPerson {
		return o.ID
	}
	return ""
}

// teamIntakeWorkstream is ws when it can be team id's intake.
func teamIntakeWorkstream(ws factory.OrgWorkstream, id string) bool {
	return ws.ArchivedAt == nil && !ws.Space && ws.Owner.Kind == api.OwnerTeam && ws.Owner.ID == id
}

// setTeamIntake names where a team's requests land, or none with an empty
// workstream. Only the operator sets it, as only the operator shapes teams.
func (h *Handler) setTeamIntake(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) || !h.requireOperator(w, r) {
		return
	}
	var body api.TeamIntake
	if !h.decode(w, r, &body, false) {
		return
	}
	id := r.PathValue("id")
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
		if wsID == "" {
			t.Intake = nil
			return nil
		}
		if receiver != "" && !slices.Contains(t.Members, receiver) {
			return errIntakeNotMember
		}
		t.Intake = &store.TeamIntake{Workstream: wsID, Receiver: receiver, Review: body.Review}
		return nil
	})
	if errors.Is(err, errIntakeNotMember) {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if h.teamFailed(w, err) {
		return
	}
	h.recordTeam(r, id, "set team intake", wsID)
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
	var hold *teamHold
	if team.Intake.Review {
		// A REVIEW WITH NOBODY TO REVIEW FAILS CLOSED: the request is not
		// let through unreviewed.
		reviewer := teamReviewer(team, ws)
		if reviewer == "" {
			h.fail(w, http.StatusConflict, errTeamNoReviewer.Error())
			return
		}
		hold = &teamHold{team: team.Name, reviewer: factory.PersonRef{ID: reviewer, Name: h.personNames()(reviewer)}}
	}
	h.sendRequest(w, r, v, ws, receiver, hold)
}
