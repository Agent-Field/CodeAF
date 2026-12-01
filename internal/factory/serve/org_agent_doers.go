package serve

import (
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE ORGANIZATION'S AGENT LIST IS WHO A WORKSTREAM'S TASKS MAY BE DONE BY
// (org-space DESIGN §4.6). [Config.WorkstreamAgents] is what a task's named
// doer is checked against, and the organization's agent store keeps them. When the
// door that builds this server leaves the seam empty and the server keeps a
// store, the seam reads that store: the agents a workstream has had shared
// into it, or added from the organization's list, and that still stand there.
// An agent nobody shared into the workstream is not one of its doers, and an
// agent its person unshared or deleted stops being one at once.

// sharedWorkstreamAgents is ws's agents, read from the organization's store,
// in the order they were added, with each name and instructions as the
// brief a task it does is started with.
func (h *Handler) sharedWorkstreamAgents(ws factory.OrgWorkstream) []WorkstreamAgent {
	if h.config.Store == nil {
		return nil
	}
	agents, err := h.config.Store.OrgAgents()
	if err != nil {
		return nil
	}
	var out []WorkstreamAgent
	for _, l := range orgProjectAgentLinks(ws, agents) {
		a, ok := agents[l.Agent]
		if !ok || !linkStands(l, a) {
			continue
		}
		out = append(out, WorkstreamAgent{ID: a.ID, Name: a.Name, Brief: a.Instructions, Crew: a.Helper != "", Helper: a.Helper})
	}
	return out
}

// An explicit chat conversion links the newly formed crew to its project.
func orgProjectAgentLinks(ws factory.OrgWorkstream, agents factory.OrgAgents) []factory.WorkstreamAgentLink {
	var crews []factory.WorkstreamAgentLink
	for id, a := range agents {
		if !a.ChatDisabled && a.CrewProject == ws.ID && a.Helper != "" && !slices.ContainsFunc(ws.Agents, func(link factory.WorkstreamAgentLink) bool { return link.Agent == id }) {
			crews = append(crews, factory.WorkstreamAgentLink{Agent: id, By: a.Owner, At: a.UpdatedAt})
		}
	}
	slices.SortFunc(crews, func(a, b factory.WorkstreamAgentLink) int { return strings.Compare(a.Agent, b.Agent) })
	return append(slices.Clone(ws.Agents), crews...)
}
