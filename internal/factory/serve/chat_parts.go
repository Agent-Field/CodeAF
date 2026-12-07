package serve

import "github.com/Agent-Field/codeaf/internal/factory/api"

// chatPartsFor answers, for person's chats in ws, the model each part of a
// chat uses (hello org_chat_parts), read the way a turn picks it:
//
//   - answer: the chat's own model ([Handler.chatModel]), else the server's
//     one model while this server runs agents (the model org_agents names).
//   - planning: the chat's own model, else the person's planning model
//     ([Handler.afiPlanningModel]); absent when neither is set, since a
//     planning turn is then refused.
//
// A chat run on its person's computer (run_on) names only its own model:
// what that computer falls back to is not this server's to say.
func (h *Handler) chatPartsFor(ws, person string) func(chatMeta) []api.AgentChatPart {
	server := ""
	if h.serverAgentServed() && h.config.AfiBriefModel != nil {
		server = h.config.AfiBriefModel()
	}
	planning := ""
	if prefs, err := h.readAfiPreferences(ws, person); err == nil && prefs.PlanningModel != "" {
		planning = h.textModel(prefs.PlanningModel)
	}
	return func(m chatMeta) []api.AgentChatPart {
		own := ""
		if m.Model != "" {
			own = h.textModel(m.Model)
		}
		answer, plan := own, own
		if own == "" && m.RunOn == "" {
			answer, plan = server, planning
		}
		var out []api.AgentChatPart
		if answer != "" {
			out = append(out, api.AgentChatPart{Part: api.ChatPartAnswer, Model: answer})
		}
		if plan != "" {
			out = append(out, api.AgentChatPart{Part: api.ChatPartPlanning, Model: plan})
		}
		return out
	}
}
