package serve

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── AN ORGANIZATION'S CREWS, READ WITH ITS OWN RULES ──
//
// A crew is an agent whose person brought helpers into its chat. It is read
// by whoever could already know it: its person, everyone once it is on the
// organization's list and the operator while it waits on them ([agentSeen]),
// and a person who sees a live project that lists it (the project's agent
// roster already names it to them). The read widens nothing: it carries no
// instructions or helper brief, and the crew's chat only to its person.

// crewWire is crew a as v may read it, and whether v may read it at all.
func (h *Handler) crewWire(v Viewer, a factory.OrgAgent, all factory.OrgWorkstreams, nameOf func(string) string) (api.OrgCrew, bool) {
	if a.Helper == "" {
		return api.OrgCrew{}, false
	}
	owner := factory.NormalizeHandle(a.Owner)
	out := api.OrgCrew{ID: a.ID, Name: a.Name, Owner: owner, StartedBy: owner, Mine: owner == v.Handle, Projects: []api.OrgCrewProject{}}
	if !a.CrewStartedAt.IsZero() {
		out.StartedAt = a.CrewStartedAt.UTC().Format(time.RFC3339Nano)
	}
	if name := nameOf(owner); name != owner {
		out.OwnerName = name
	}
	if out.Mine {
		out.Chat = a.OriginChat
	}
	for _, ws := range all {
		if ws.ArchivedAt != nil || !v.canSee(ws) {
			continue
		}
		for _, l := range orgProjectAgentLinks(ws, factory.OrgAgents{a.ID: a}) {
			if l.Agent == a.ID && linkStands(l, a) {
				out.Projects = append(out.Projects, api.OrgCrewProject{ID: ws.ID, Name: ws.Name})
				break
			}
		}
	}
	slices.SortFunc(out.Projects, func(x, y api.OrgCrewProject) int { return strings.Compare(x.ID, y.ID) })
	return out, agentSeen(v, a) || len(out.Projects) > 0
}

func (h *Handler) listOrgCrews(w http.ResponseWriter, r *http.Request) {
	v, ok := h.agentCaller(w, r)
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
	out := api.OrgCrewList{Crews: []api.OrgCrew{}}
	for _, a := range agents {
		crew, seen := h.crewWire(v, a, all, nameOf)
		if !seen {
			continue
		}
		if _, crew.LastActivityAt, err = h.crewConversation(a); h.failed(w, err) {
			return
		}
		out.Crews = append(out.Crews, crew)
	}
	// Each crew is its agent and the helper it brought; neither is in another.
	agentsHeld := 2 * len(out.Crews)
	out.Agents = &agentsHeld
	slices.SortFunc(out.Crews, func(a, b api.OrgCrew) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	h.write(w, http.StatusOK, out)
}

func (h *Handler) getOrgCrew(w http.ResponseWriter, r *http.Request) {
	v, ok := h.agentCaller(w, r)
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
	crew, seen := h.crewWire(v, agents[r.PathValue("crew")], all, h.personNames())
	if !seen {
		h.fail(w, http.StatusNotFound, "There is no such crew here.")
		return
	}
	crew.Messages, crew.LastActivityAt, err = h.crewConversation(agents[r.PathValue("crew")])
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, crew)
}

// crewConversation is how many messages (the person's and the agent's) a's
// chat holds, nil when the chat cannot be found, and when the crew last did
// anything (RFC 3339): the chat's latest entry, or when the crew started when
// nothing has been said since; empty when neither is known. It reads the chat
// where its resource says it is, under the same lock a transcript read takes.
func (h *Handler) crewConversation(a factory.OrgAgent) (*int, string, error) {
	last := a.CrewStartedAt
	at := func() string {
		if last.IsZero() {
			return ""
		}
		return last.UTC().Format(time.RFC3339Nano)
	}
	if a.OriginChat == "" {
		return nil, at(), nil
	}
	row, found, err := h.config.Store.Resource(chatKind, a.OriginChat)
	if err != nil || !found || !chatLocationValid(row) || !safeWorkstreamFolder(row.Parent.ID) {
		return nil, at(), err
	}
	seat := agentSeat{row.Parent.ID, row.Owner.ID, row.ID}
	h.agentDesk.mu.Lock()
	defer h.agentDesk.mu.Unlock()
	if !h.chatExists(seat) {
		return nil, at(), nil
	}
	_, _, entries, err := h.agentTranscript(seat, false)
	if err != nil {
		return nil, "", err
	}
	n := 0
	for _, e := range entries {
		if e.Kind == api.AgentEntryPerson || e.Kind == api.AgentEntryAgent {
			n++
		}
		if t, err := time.Parse(time.RFC3339Nano, e.At); err == nil && t.After(last) {
			last = t
		}
	}
	return &n, at(), nil
}
