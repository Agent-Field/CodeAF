package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A TEAM'S WEEKLY STATUS, SENT AFTER A PERSON REVIEWS IT (FL6d) ─────────
//
//	POST /v1/workstreams/{id}/tasks/{tid}/send_to_team  {"text": "..."} -> TeamStatusSent
//
// A standing order on a team-owned workstream drafts the team's status as
// the result of its run's task. Nothing reaches the team on the order's say:
// A PERSON SENDS IT, with the words they approved, once the run is done.
//
//   - The sender is a person (never an agent) who may change the workstream
//     and either looks after it or owns the run's task.
//   - The task came from a standing order, and the workstream is owned by a
//     team; the draft goes to that team's members, the sender aside, who are
//     still members of the organization.
//   - Each member gets it as a direct message from the sender that mentions
//     them, so it lands in their Inbox (GET /v1/messages/mentions) beside the
//     other messages for them. Its id is the run and the member, so sending
//     the same run again delivers nothing new.

// teamStatusTextMost bounds the draft as a direct message is bounded.
const teamStatusTextMost = 32 << 10

func (h *Handler) teamStatusRoutes() {
	h.route("/v1/workstreams/{id}/tasks/{tid}/send_to_team", map[string]http.HandlerFunc{http.MethodPost: h.sendTeamStatus})
}

func (h *Handler) sendTeamStatus(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	ws, v, t, _, ok := h.oneTask(w, r)
	if !ok {
		return
	}
	me := factory.NormalizeHandle(v.Handle)
	if v.Agent != nil || me == "" || !h.orgMessageMember(r, me) || !v.canWrite(ws) ||
		(!v.stewards(ws) && factory.NormalizeHandle(t.Owner.ID) != me) {
		h.fail(w, http.StatusForbidden, "only a person who looks after this workstream or owns this run sends its status to the team")
		return
	}
	if t.CameFrom.Kind != factory.TaskByOrder {
		h.fail(w, http.StatusUnprocessableEntity, "only a standing order's run sends a status to the team")
		return
	}
	if ws.Owner.Kind != factory.ShareToTeam {
		h.fail(w, http.StatusUnprocessableEntity, "this workstream is not owned by a team")
		return
	}
	var body api.TeamStatusSend
	if !h.decode(w, r, &body, false) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > teamStatusTextMost {
		h.fail(w, http.StatusUnprocessableEntity, "the status is 1 to 32768 bytes")
		return
	}
	if t.State != factory.TaskDone {
		h.fail(w, http.StatusConflict, "this run is not done: review its draft first")
		return
	}
	teams, err := h.config.Store.Teams()
	if h.failed(w, err) {
		return
	}
	var members []string
	for _, team := range teams {
		if team.ID == ws.Owner.ID {
			members = team.Members
		}
	}
	now := h.clock().UTC()
	var msgs []factory.OrgDirectMessage
	for _, m := range members {
		m = factory.NormalizeHandle(m)
		if m == "" || m == me || !h.orgMessageMember(r, m) {
			continue
		}
		msgs = append(msgs, factory.OrgDirectMessage{
			ID:     "msg_status_" + ws.ID + "_" + t.ID + "_" + m,
			Sender: me, Recipient: m, Text: text, Mentions: []string{m}, SentAt: now, Revision: 1,
		})
	}
	out := api.TeamStatusSent{Team: ws.Owner.ID, SentTo: []string{}, AlreadySent: []string{}}
	fresh, err := h.config.Store.DeliverOrgDirectMessages(msgs)
	if h.failed(w, err) {
		return
	}
	for i, msg := range msgs {
		if fresh[i] {
			out.SentTo = append(out.SentTo, msg.Recipient)
		} else {
			out.AlreadySent = append(out.AlreadySent, msg.Recipient)
		}
	}
	h.write(w, http.StatusOK, out)
}
