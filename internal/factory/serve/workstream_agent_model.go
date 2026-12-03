package serve

import (
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// agentServingModel is the model and effort this server answers seat's
// ordinary messages on, as the project agent's composer labels it.
//
// IT IS SAID ONLY WHERE IT IS TRUE AND ONLY TO WHOM IT CONCERNS: to a person
// who can talk to the agent (the same edit right that sends a message), and
// only when this server answers the conversation. A workstream whose agent
// runs on its driver's laptop is answered on that laptop's model, which the
// server does not know, so both are left out rather than guessed. An
// approved planning quote names its own model for that one turn; the quote
// says so itself.
func (h *Handler) agentServingModel(ws factory.OrgWorkstream, v wsViewer, seat agentSeat) (string, string) {
	if seat.chat == "" && !ws.Space && h.agentRunner() != factory.AgentRunnerServer {
		return "", ""
	}
	return h.serverModel(ws, v, seat)
}

// serverModel is agentServingModel for a conversation this server answers
// whatever runs Afi's pane: a person's own chat, started or not.
func (h *Handler) serverModel(ws factory.OrgWorkstream, v wsViewer, seat agentSeat) (string, string) {
	if h.config.WorkstreamAgent == nil || h.config.WorkstreamAgentModel == nil || h.config.Store == nil || !v.canWrite(ws) {
		return "", ""
	}
	// The turn's own profile, as [Handler] hands the runner its folder: the
	// bottom rung of the model choice is read there.
	profile := filepath.Join(h.agentDir(seat), "agent", "profile")
	model, effort := roles.SplitEffort(h.config.WorkstreamAgentModel(profile))
	return model, effort
}
