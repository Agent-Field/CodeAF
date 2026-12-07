package serve

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func chatAgentID(chat string) string {
	return "ag_" + strings.TrimPrefix(chat, "ch_")
}

func chatOriginAgent(agents factory.OrgAgents, person, chat string) (factory.OrgAgent, bool) {
	a, ok := agents[chatAgentID(chat)]
	return a, ok && a.OriginChat == chat && a.Owner == person
}

func alwaysOnChatAgent(agents factory.OrgAgents, person, chat string) (factory.OrgAgent, bool) {
	a, found := chatOriginAgent(agents, person, chat)
	return a, found && !a.ChatDisabled
}

func chatModeRev(a factory.OrgAgent) int { return max(1, a.ChatModeRev) }

func (h *Handler) switchChatAlwaysOn(w http.ResponseWriter, r *http.Request) {
	h.keepChatAgent(w, r, false)
}

func (h *Handler) bringChatHelpers(w http.ResponseWriter, r *http.Request) {
	h.keepChatAgent(w, r, true)
}

func (h *Handler) keepChatAgent(w http.ResponseWriter, r *http.Request, crew bool) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if !h.requireVerb(w, h.spacesServed() && h.config.WorkstreamAgent != nil) {
		return
	}
	person := h.orgActor(r)
	chat, ok := h.chatOf(w, ws, person, r.PathValue("chat"))
	if !ok {
		return
	}
	if h.chatRunsOn(agentSeat{ws.ID, person, chat}) != "" {
		// An always-on agent answers here; this chat runs on its computer.
		h.fail(w, http.StatusConflict, chatRunsElsewhereWords)
		return
	}
	var body api.AgentChatCrew
	if crew {
		if !h.decode(w, r, &body, false) {
			return
		}
		body.Helper = strings.TrimSpace(body.Helper)
		if body.Helper == "" || len(body.Helper) > api.OrgAgentInstructionsMost {
			h.fail(w, http.StatusUnprocessableEntity, "a helper needs instructions of at most 8000 bytes")
			return
		}
	} else {
		var input api.OrgAgentNew
		if !h.decode(w, r, &input, false) {
			return
		}
		body.Name, body.Instructions = input.Name, input.Instructions
	}
	name, instructions, _, err := h.agentFields(body.Name, body.Instructions, "")
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var a factory.OrgAgent
	status := http.StatusCreated
	err = h.config.Store.WithResourceMove(func(store.ResourceMove) error {
		var err error
		v, err = h.itemViewer(r)
		if err != nil {
			return err
		}
		cur, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return err
		}
		if !found || v.Agent != nil || v.Handle != person || !v.canWrite(cur) {
			return chatMoveRefusal{http.StatusNotFound, errChatNotHere.Error()}
		}
		if cur.Space && !crew {
			return chatMoveRefusal{http.StatusUnprocessableEntity, "Move the chat to a project before switching it to Always on."}
		}
		if cur.ArchivedAt != nil {
			return chatMoveRefusal{http.StatusConflict, workstreamArchivedWords}
		}
		seat := agentSeat{ws.ID, person, chat}
		h.agentDesk.mu.Lock()
		defer h.agentDesk.mu.Unlock()
		meta, ok := readChatMeta(h.agentDir(seat))
		if !ok || !chatIDPattern.MatchString(chat) {
			return chatMoveRefusal{http.StatusNotFound, errChatNotHere.Error()}
		}
		if meta.Agent != "" && !crew {
			return chatMoveRefusal{http.StatusConflict, "This chat already has a named agent."}
		}
		if current := h.agentDesk.agents[seat]; current != nil && (current.state.State != api.AgentIdle || !current.runEnded()) {
			return chatMoveRefusal{http.StatusConflict, "Wait for the agent to finish or stop it before switching it to Always on."}
		}
		_, err = h.config.Store.EditOrgAgents(func(all factory.OrgAgents) error {
			if existing, found := chatOriginAgent(all, person, chat); found {
				status, a = http.StatusOK, existing
				if !existing.ChatDisabled && (!crew || existing.Helper != "") {
					return nil
				}
				a.Name, a.Instructions = name, instructions
				a.ChatDisabled, a.ChatModeRev = false, chatModeRev(existing)+1
			}
			n := 0
			for _, existing := range all {
				if factory.NormalizeHandle(existing.Owner) == person {
					n++
				}
			}
			if a.ID == "" && n >= api.OrgAgentsPerPersonMost {
				return errTooManyAgents
			}
			now := h.clock().UTC()
			if a.ID == "" {
				a = factory.OrgAgent{ID: chatAgentID(chat), Name: name, Instructions: instructions, Owner: person,
					OriginChat: chat, CreatedAt: now}
			}
			if crew && !cur.Space {
				if len(orgProjectAgentLinks(cur, all)) >= api.WorkstreamAgentsMost {
					return errWorkstreamAgentsFull
				}
				a.CrewProject = cur.ID
			}
			if crew && a.Helper == "" {
				a.CrewStartedAt = now
			}
			a.Helper, a.UpdatedAt = body.Helper, now
			all[a.ID] = a
			return nil
		})
		return err
	})
	var refusal chatMoveRefusal
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return
	}
	if errors.Is(err, errWorkstreamAgentsFull) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		h.agentFailed(w, err)
		return
	}
	h.publishAgent(agentSeat{ws.ID, person, chat}, api.AgentEvent{AgentState: &api.AgentState{State: api.AgentIdle}})
	if a.CrewProject != "" {
		h.publishWorkstreams(api.EventWorkstreamChanged, person, &ws, ws)
	}
	h.write(w, status, h.orgAgentWire(v, a, nil, h.personNames()))
}

func (h *Handler) switchChatAlwaysOff(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed() && h.config.WorkstreamAgent != nil) {
		return
	}
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	person := h.orgActor(r)
	chat, ok := h.chatOf(w, ws, person, r.PathValue("chat"))
	if !ok {
		return
	}
	rev, err := strconv.Atoi(strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`))
	if err != nil || rev < 1 {
		h.fail(w, http.StatusPreconditionRequired, "If-Match must carry the rev you read")
		return
	}
	seat := agentSeat{ws.ID, person, chat}
	err = h.config.Store.WithResourceMove(func(store.ResourceMove) error {
		v, err := h.itemViewer(r)
		if err != nil {
			return err
		}
		cur, found, err := h.config.Store.Workstream(ws.ID)
		if err != nil {
			return err
		}
		if !found || v.Agent != nil || v.Handle != person || !v.canWrite(cur) {
			return chatMoveRefusal{http.StatusNotFound, errChatNotHere.Error()}
		}
		if cur.Space || cur.ArchivedAt != nil {
			return chatMoveRefusal{http.StatusConflict, "The chat must be in an active project to switch Always on off."}
		}
		h.agentDesk.mu.Lock()
		defer h.agentDesk.mu.Unlock()
		if !h.chatExists(seat) {
			return chatMoveRefusal{http.StatusNotFound, errChatNotHere.Error()}
		}
		_, err = h.config.Store.EditOrgAgents(func(all factory.OrgAgents) error {
			a, found := chatOriginAgent(all, person, chat)
			if !found || a.ChatDisabled || chatModeRev(a) != rev {
				return chatMoveRefusal{http.StatusPreconditionFailed, "The chat's Always on setting changed. Read the chat again."}
			}
			if current := h.agentDesk.agents[seat]; current != nil && (current.state.State != api.AgentIdle || !current.runEnded()) {
				return chatMoveRefusal{http.StatusConflict, "Wait for the chat to finish or stop it before switching it off."}
			}
			a.ChatDisabled = true
			a.ChatModeRev = rev + 1
			a.UpdatedAt = h.clock().UTC()
			all[a.ID] = a
			return nil
		})
		return err
	})
	var refusal chatMoveRefusal
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return
	}
	if err != nil {
		h.agentFailed(w, err)
		return
	}
	h.publishAgent(seat, api.AgentEvent{AgentState: &api.AgentState{State: api.AgentIdle}})
	h.publishWorkstreams(api.EventWorkstreamChanged, person, &ws, ws)
	h.write(w, http.StatusOK, api.AgentChatAlwaysOff{Chat: chat})
}
