package serve

import (
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ASKING ONE OF THE ORGANIZATION'S AGENTS FROM OUTSIDE IT ────────────────
//
//	GET  /v1/agents/reachable   the agents the caller may chat with from their space
//	POST /v1/agents/{id}/ask    one message to one of them, as the caller
//
// A person on a canvas of their own computer @mentions one of the
// organization's agents. The organization's server cannot read that canvas,
// so the message goes where any of the person's talks with that agent go: a
// chat of their own, in their space, with that agent. It is the SAME CHAT AND
// THE SAME RULES as one they started there themselves (chats.go,
// workstream_agent.go sendAgentMessage):
//
//   - only a signed-in member asks, as themselves; no agent and no bot does;
//   - the agent is one chatAgent lets them chat with in their space: their
//     own, or one on the organization's list, as the space's team policy
//     allows; any other is answered as no agent at all;
//   - what it spends is posted to their space under them, and stops at their
//     space's monthly limit, the chat's daily cap, the organization's monthly
//     cap and a crew's cap, exactly as their other chats do. The message is an
//     ordinary one: a priced message is quoted and sent through the chat's own
//     estimate and send, on the workstream and chat this answers.
//
// One chat per agent and place: the first ask from a canvas makes it, titled
// with the canvas's name, and later asks from that canvas go into it.

func (h *Handler) orgAgentAskRoutes() {
	h.route("/v1/agents/reachable", map[string]http.HandlerFunc{http.MethodGet: h.reachableOrgAgents})
	h.route("/v1/agents/{agent}/ask", map[string]http.HandlerFunc{http.MethodPost: h.askOrgAgent})
}

// askCaller is the signed-in person asking and their space, or the refusal
// written. An agent or a bot never asks for a person.
func (h *Handler) askCaller(w http.ResponseWriter, r *http.Request) (wsViewer, factory.OrgWorkstream, bool) {
	v, ok := h.agentCaller(w, r)
	if !ok {
		return v, factory.OrgWorkstream{}, false
	}
	if _, agent := agentCallOf(r); agent || v.Agent != nil || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "only a signed-in person asks an agent from their own place")
		return v, factory.OrgWorkstream{}, false
	}
	space, err := h.ensureSpace(v.Handle)
	if h.failed(w, err) {
		return v, space, false
	}
	if !v.canWrite(space) {
		h.fail(w, http.StatusForbidden, "only its person talks in their space")
		return v, space, false
	}
	return v, space, true
}

// reachableOrgAgents is GET /v1/agents/reachable: the agents the caller may
// ask, each as GET /v1/agents shows it.
func (h *Handler) reachableOrgAgents(w http.ResponseWriter, r *http.Request) {
	v, space, ok := h.askCaller(w, r)
	if !ok {
		return
	}
	agents, err := h.config.Store.OrgAgents()
	if h.failed(w, err) {
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	nameOf := h.personNames()
	out := api.OrgAgentList{Agents: []api.OrgAgent{}}
	for id := range agents {
		if a, ok := h.chatAgent(space, v.Handle, id); ok {
			out.Agents = append(out.Agents, h.orgAgentWire(v, a, all, nameOf))
		}
	}
	slices.SortFunc(out.Agents, func(a, b api.OrgAgent) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	h.write(w, http.StatusOK, out)
}

// askPlace checks where an ask comes from, as one line of words.
func askPlace(p api.OrgAgentPlace) (api.OrgAgentPlace, bool) {
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	p = api.OrgAgentPlace{Kind: strings.TrimSpace(p.Kind), ID: strings.TrimSpace(p.ID), Name: clean(p.Name), Frame: clean(p.Frame), Node: clean(p.Node)}
	for _, s := range []string{p.ID, p.Name, p.Frame, p.Node} {
		if len(s) > api.OrgAgentPlaceMost || !utf8.ValidString(s) {
			return p, false
		}
	}
	return p, p.Kind == api.OrgAgentPlaceCanvas && p.ID != "" && p.Name != "" && !strings.ContainsAny(p.ID, " \t\r\n/")
}

// askLine is the message the agent reads: where the person is, then their
// words.
func askLine(p api.OrgAgentPlace, text string) string {
	where := "On my canvas “" + p.Name + "”"
	if p.Frame != "" {
		where += ", frame “" + p.Frame + "”"
	}
	if p.Node != "" {
		where += ", at “" + p.Node + "”"
	}
	return where + ":\n" + text
}

// askChat is the caller's chat with agent from place in their space, made on
// the first ask. It writes the refusal and answers ok false.
func (h *Handler) askChat(w http.ResponseWriter, v wsViewer, space factory.OrgWorkstream, a factory.OrgAgent, place api.OrgAgentPlace) (string, bool) {
	key := place.Kind + ":" + place.ID
	for _, c := range h.myChats(space.ID, v.Handle, false) {
		if m, ok := readChatMeta(h.chatDir(space.ID, v.Handle, c.ID)); ok && m.Agent == a.ID && m.Place == key && m.RunOn == "" {
			return c.ID, true
		}
	}
	if !h.mayCreateResource(w, v) {
		return "", false
	}
	if len(h.myChats(space.ID, v.Handle, false)) >= api.AgentChatsMost {
		h.fail(w, http.StatusConflict, "you keep 500 chats here already; delete one first")
		return "", false
	}
	title := place.Name
	if len(title) > api.AgentChatTitleMost {
		title = chatTitleFrom(title)
	}
	row, err := h.keepNewChat(v, space, v.Handle, title, a.ID, "", "", nil, nil)
	if h.accessFailed(w, err) {
		return "", false
	}
	dir := h.chatDir(space.ID, v.Handle, row.ID)
	h.agentDesk.mu.Lock()
	if m, ok := readChatMeta(dir); ok {
		m.Place = key
		err = writeChatMeta(dir, m)
	}
	h.agentDesk.mu.Unlock()
	if h.failed(w, err) {
		return "", false
	}
	h.noteAgentUse(a.ID, v.Handle)
	if row.Visibility != acl.Private {
		res := h.registeredResource(row, space)
		h.publishAccessEvent(res.ref, v.Handle, h.audienceOf(res.item))
	}
	return row.ID, true
}

// askOrgAgent is POST /v1/agents/{id}/ask: the caller's words to that agent,
// in their chat with it for this place, answered there in the background.
func (h *Handler) askOrgAgent(w http.ResponseWriter, r *http.Request) {
	v, space, ok := h.askCaller(w, r)
	if !ok {
		return
	}
	a, ok := h.chatAgent(space, v.Handle, r.PathValue("agent"))
	if !ok {
		// Not told apart from an agent that does not exist.
		h.fail(w, http.StatusNotFound, errAgentGone.Error())
		return
	}
	var body api.OrgAgentAsk
	if !h.decode(w, r, &body, false) {
		return
	}
	place, ok := askPlace(body.Place)
	if !ok {
		h.fail(w, http.StatusUnprocessableEntity, `place is {kind:"canvas", id, name, frame?, node?}, each at most 120 bytes`)
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(askLine(place, text)) > api.AgentMessageMost {
		h.fail(w, http.StatusUnprocessableEntity, "a message is 1 to 16384 bytes of words")
		return
	}
	if h.config.WorkstreamAgent == nil {
		h.fail(w, http.StatusNotFound, "this organization's server does not run agents")
		return
	}
	// A chat that cannot take the message now (the space's limit, the
	// organization's cap, no key) is not made for it.
	if can, cannot := h.agentCannot(space, v, ""); !can && cannot != "" {
		h.fail(w, http.StatusConflict, cannot)
		return
	}
	chat, ok := h.askChat(w, v, space, a, place)
	if !ok {
		return
	}
	asker, chat, ok := h.sendAgentMessage(w, r, space, v, &api.AgentMessageNew{Text: askLine(place, text), TZ: body.TZ, Chat: chat})
	if !ok {
		return
	}
	out := api.OrgAgentAsked{Workstream: space.ID, Chat: chat, Agent: api.AgentRef{ID: a.ID, Name: a.Name, Handle: a.Handle}}
	for _, e := range slices.Backward(h.agentWire(r, space, v, asker, chat, 0).Entries) {
		if e.Kind == api.AgentEntryPerson && e.By == asker {
			out.Turn = e.Turn
			break
		}
	}
	h.write(w, http.StatusAccepted, out)
}
