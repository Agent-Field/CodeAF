package serve

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// ── WHO CHANGED THE ORGANIZATION ───────────────────────────────────────────
//
// Every change to the organization itself (a team, a workstream, a go-ahead
// policy, the factory's rules, routes, spending defaults and settings) is
// written to the factory's record, the same append-only history a job's
// decisions go to, with the person the server resolved from the sign-in as
// its actor. NO CLIENT FIELD EVER NAMES THE ACTOR. A change is recorded only
// after it was saved, and a record that cannot be written is not a failure of
// the change: the change already happened, and refusing it now would only
// tell the person it did not.
//
// A change to one workstream (or the go-ahead policy of one) is part of that
// workstream: the audit list and its live push show it only to those who may
// see the workstream (orgRecordVisible), and GET /v1/workstreams/{id}/activity
// lists them.

// orgObject prefixes, so the visibility check and the activity route agree.
const (
	orgObjectTeam       = "team:"
	orgObjectWorkstream = "workstream:"
	orgObjectPolicy     = "policy:"
	orgObjectFactory    = "factory"
	orgObjectResource   = "resource:"
)

// recordOrg appends one organization change made by the caller. It is a
// no-op on a factory without a record and on a caller with no handle (the
// host's own token on a solo factory), whose change still stands.
func (h *Handler) recordOrg(r *http.Request, kind, verb, object, detail string) {
	if h.config.Record == nil {
		return
	}
	who := h.orgActor(r)
	if who == "" {
		return
	}
	operator := operatorOnly[kind]
	if strings.HasPrefix(object, botAgentPrefix) {
		operator = h.isOperator(r)
	}
	h.appendOrg(r, kind, verb, object, detail, who, operator)
}

// appendOrg writes one organization change made by who, marked as made as
// operator or not.
func (h *Handler) appendOrg(r *http.Request, kind, verb, object, detail, who string, operator bool) {
	_, err := h.config.Record.Append(r.Context(), record.Event{Kind: kind, Verb: verb, Object: object,
		Handle: who, Detail: strings.TrimSpace(detail),
		Actor: record.Actor{Kind: "person", Name: "@" + who, Operator: operator}})
	logRefusedOrgChange(kind, verb, err)
}

// logRefusedOrgChange says out loud that an organization change did not
// reach the record. The change itself stands, so the writer goes on; a verb
// missing from record.OrgVerbs is the usual cause.
func logRefusedOrgChange(kind, verb string, err error) {
	if err != nil {
		slog.Error("organization change not recorded", "kind", kind, "verb", verb, "error", err)
	}
}

// operatorOnly are the kinds only the operator may make, so their actor is
// marked as acting as operator. A workstream or a go-ahead is changed through
// a person's own rights on it, whoever they are.
var operatorOnly = map[string]bool{record.TeamChanged: true, record.RulesChanged: true,
	record.RoutesChanged: true, record.SpendingChanged: true, record.SettingsChanged: true, record.OrgPolicyChanged: true,
	record.PipelinesChanged: true}

// orgActor is the handle the caller is, or "" when there is none. The
// operator's host token is the claimed operator's login.
func (h *Handler) orgActor(r *http.Request) string {
	who, err := h.callerHandle(r)
	if err == nil {
		if who = factory.NormalizeHandle(who); who != "" {
			return who
		}
	}
	if h.isOperator(r) {
		return factory.NormalizeHandle(h.operatorLogin(r))
	}
	return ""
}

// recordWorkstream is one change to workstream id.
func (h *Handler) recordWorkstream(r *http.Request, id, verb, detail string) {
	h.recordOrg(r, record.WorkstreamChanged, verb, orgObjectWorkstream+id, detail)
}

// recordTeam is one change to team id.
func (h *Handler) recordTeam(r *http.Request, id, verb, detail string) {
	h.recordOrg(r, record.TeamChanged, verb, orgObjectTeam+id, detail)
}

// recordTeamByLead is one change to team id made by its lead, who acts
// through the lead's own grant and not as operator.
func (h *Handler) recordTeamByLead(r *http.Request, id, verb, detail, lead string) {
	if h.config.Record == nil || lead == "" {
		return
	}
	h.appendOrg(r, record.TeamChanged, verb, orgObjectTeam+id, strings.TrimSpace(detail+" as team lead"), lead, false)
}

// changedFields names the fields a workstream patch sent, in a fixed order,
// for the record's detail; the content itself is never copied into the
// record, which every member of the organization can read.
func changedFields(names ...string) string {
	return strings.Join(names, ", ")
}

// orgRecordVisible filters out the changes to workstreams the caller may not
// see. Every other organization change (teams, the factory's own rules) is
// read by every member, the same as the things themselves.
func (h *Handler) orgRecordVisible(r *http.Request, events []record.Event) []record.Event {
	r = h.withJobSight(r)
	seen := map[string]bool{}
	out := events[:0:0]
	for _, e := range events {
		if strings.HasPrefix(e.Object, botAgentPrefix) {
			if h.isOperator(r) || h.orgActor(r) == e.Handle && !h.profileless(r) {
				out = append(out, e)
			}
			continue
		}
		if ref, isResource := strings.CutPrefix(e.Object, orgObjectResource); isResource {
			ok, cached := seen[e.Object]
			if !cached && h.config.Store != nil {
				kind, id, _ := strings.Cut(ref, "/")
				res, found, err := h.lookupAccessResource(kind, id)
				if err == nil && found {
					v, err := h.itemViewer(r)
					ok = err == nil && can(v, res.item, factory.RoleView)
				}
				seen[e.Object] = ok
			}
			if ok {
				out = append(out, e)
			}
			continue
		}
		id := orgRecordWorkstream(e)
		if id != "" && h.mode() != api.FactorySolo {
			if job := workstreamRecordJob(e); job > 0 && !h.jobIDReadable(r, job) {
				continue
			}
		}
		if id == "" {
			out = append(out, e)
			continue
		}
		ok, cached := seen[id]
		if !cached {
			known, see, _, err := h.orgWorkstreamAccess(r, id)
			ok = err == nil && known && see
			// A workstream that is gone from the store (purged), or a caller
			// the workstream rules cannot place, is the operator's alone to
			// read about: the operator removed it, and still answers for it.
			if err != nil || !known {
				ok = h.isOperator(r)
			}
			seen[id] = ok
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}

// workstreamRecordJob routes existing project records using their server-written
// job or task reference, so older records receive the same read checks.
func workstreamRecordJob(e record.Event) int {
	switch e.Verb {
	case "added job", "removed job":
		job, _ := strconv.Atoi(strings.TrimPrefix(e.Detail, "job "))
		return job
	case "changed task", "answered task", "started tasks", "added a view":
		if job, ok := factory.IsJobTask(e.Detail); ok {
			return job
		}
	}
	return 0
}

// orgRecordWorkstream is the workstream an organization change belongs to,
// or "".
func orgRecordWorkstream(e record.Event) string {
	if e.Job != 0 {
		return ""
	}
	if id, ok := strings.CutPrefix(e.Object, orgObjectWorkstream); ok {
		return id
	}
	if id, ok := strings.CutPrefix(e.Object, orgObjectPolicy); ok && strings.HasPrefix(id, workstreamIDPrefix) {
		return id
	}
	return ""
}

// workstreamActivityMost is the most changes one activity read answers: the
// newest ones, in the order they happened.
const workstreamActivityMost = 500

// workstreamActivity answers GET /v1/workstreams/{id}/activity: every
// recorded change to the workstream and its go-aheads, oldest first, with the
// people who made them. A workstream the caller cannot see is 404, as its own
// route answers. ?since=<RFC3339> and ?limit=<n> narrow it.
func (h *Handler) workstreamActivity(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	var since time.Time
	if words := r.URL.Query().Get("since"); words != "" {
		var err error
		if since, err = time.Parse(time.RFC3339Nano, words); err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "since must be an RFC3339 timestamp")
			return
		}
	}
	limit := workstreamActivityMost
	if words := r.URL.Query().Get("limit"); words != "" {
		n, err := strconv.Atoi(words)
		if err != nil || n < 1 {
			h.fail(w, http.StatusUnprocessableEntity, "limit must be a positive number")
			return
		}
		limit = min(n, workstreamActivityMost)
	}
	events := []record.Event{}
	if h.config.Record != nil {
		all, err := h.config.Record.Since(r.Context(), since)
		if h.failed(w, err) {
			return
		}
		for _, e := range all {
			if orgRecordWorkstream(e) == ws.ID {
				events = append(events, e)
			}
		}
	}
	events = h.orgRecordVisible(r, events)
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	actors := make([]string, 0, len(events))
	for _, e := range events {
		actors = append(actors, e.Handle)
	}
	h.write(w, http.StatusOK, struct {
		ID     string                           `json:"id"`
		Events []record.Event                   `json:"events"`
		People map[string]factory.PersonSummary `json:"people,omitempty"`
	}{ws.ID, events, h.signedInPeople(actors)})
}
