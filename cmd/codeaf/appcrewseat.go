package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// ── a crew proposal the person or the conversation names ────────────────────
//
// crews.propose asks the conversation's model what crew it would make. When the
// person already said who ("/helpers seat @product, @design and @marketing"),
// asking the model again lost their words: it proposed a crew of its own
// choosing, from whatever the conversation held. A SEATED PROPOSAL IS BUILT
// FROM THE PERSON'S SAVED ROLES, with no model asked: each named role is one
// helper, with the role's name, instructions and model, and the proposal
// arrives as the same crew_proposal ask that Bring in helpers draws. Nothing
// is made before the person presses Start, which is crews.create {proposal}
// with every one of its checks.
//
// THE CONVERSATION CAN RAISE THE SAME CARD. A person who asks in the chat
// ("bring in @product, @design and @marketing") was told the conversation
// could not make its own team and sent to a Teams menu the app does not have.
// Every app conversation now carries the engine's crew_propose tool, which
// raises the card and nothing else: only the person's Start makes the crew.

// appSeatedProposal builds a proposal from saved roles (seat) and helpers the
// conversation describes. Every named role must exist; nothing is guessed.
func (b *appBackend) appSeatedProposal(agent, name, goal string, seat []string, helpers []appwire.ProposalHelper) (appwire.Proposal, error) {
	roles, err := b.Roles()
	if err != nil {
		return appwire.Proposal{}, err
	}
	p := appwire.Proposal{Goal: strings.TrimSpace(goal)}
	taken := map[string]bool{}
	var unknown []string
	for _, raw := range seat {
		word := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if word == "" || taken[word] {
			continue
		}
		var role *appwire.Role
		for i := range roles {
			r := &roles[i]
			if strings.EqualFold(r.Name, word) || teamstore.DeriveHandle(r.Name) == word {
				role = r
				break
			}
		}
		if role == nil {
			unknown = append(unknown, "@"+word)
			continue
		}
		handle := word
		if teamstore.ValidHandle(handle) != nil {
			handle = teamstore.DeriveHandle(role.Name)
		}
		if teamstore.ValidHandle(handle) != nil {
			return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "the role %s has no usable handle; rename it in Roles", role.Name)
		}
		brief := strings.TrimSpace(role.Instructions)
		if brief == "" {
			brief = "Works as the " + role.Name + " role when the manager hands it work."
		}
		taken[word], taken[handle] = true, true
		p.Helpers = append(p.Helpers, appwire.ProposalHelper{Handle: handle, Role: role.Name, Brief: brief, Model: role.Model})
	}
	if len(unknown) > 0 {
		return appwire.Proposal{}, appwire.Errorf(appwire.CodeNotFound, "no saved role called %s; save it in Library › Roles first, or describe it as a new helper", strings.Join(unknown, ", "))
	}
	for _, h := range helpers {
		h.Handle = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h.Handle), "@"))
		h.Brief = strings.TrimSpace(h.Brief)
		if err := teamstore.ValidHandle(h.Handle); err != nil {
			return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "invalid helper handle %q: %s", h.Handle, err)
		}
		if taken[h.Handle] {
			return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "helper @%s is proposed more than once", h.Handle)
		}
		if h.Brief == "" {
			return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "helper @%s needs an assignment", h.Handle)
		}
		taken[h.Handle] = true
		p.Helpers = append(p.Helpers, h)
	}
	if len(p.Helpers) == 0 {
		return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "a crew proposal names at least one saved role or helper")
	}
	if len(p.Helpers) > appwire.CrewStartMembersMax {
		return appwire.Proposal{}, appwire.Errorf(appwire.CodeBadParams, "a crew proposal names at most %d helpers", appwire.CrewStartMembersMax)
	}
	p.Name = strings.TrimSpace(name)
	if p.Name == "" {
		if a, err := b.find(agent); err == nil {
			b.locked(func() { p.Name = strings.TrimSpace(a.view.Title) })
		}
	}
	if p.Name == "" {
		p.Name = "Proposed crew"
	}
	if len(p.Name) > appwire.CrewNameMax {
		p.Name = strings.TrimSpace(p.Name[:appwire.CrewNameMax])
	}
	return p, nil
}

// CrewProposeSeat raises a crew proposal of the named saved roles (and any
// described helpers) in the agent's conversation, without asking its model.
func (b *appBackend) CrewProposeSeat(agent string, seat []string, goal string) error {
	return b.crewProposeNamed(agent, "", goal, seat, nil)
}

func (b *appBackend) crewProposeNamed(agent, name, goal string, seat []string, helpers []appwire.ProposalHelper) error {
	a, err := b.find(agent)
	if err != nil {
		return err
	}
	if err := b.workAllowed(a); err != nil {
		return err
	}
	p, err := b.appSeatedProposal(agent, name, goal, seat, helpers)
	if err != nil {
		return err
	}
	if b.crews() == nil {
		return appwire.Errorf(appwire.CodeClosed, "the app is closing")
	}
	b.openProposal(agent, p)
	return nil
}

// The engine's own client tool set, on every app conversation's door.
const (
	appCrewToolSet  = "codeaf.crew"
	appCrewToolName = "crew_propose"
)

const appCrewToolInstructions = "In this app a crew is formed with crew_propose and nothing else. " +
	"When the person asks for a crew, a team or helpers, call crew_propose: it shows a proposal card in this chat, " +
	"and the person presses Start on the card to make the crew, with this conversation as its manager. " +
	"Put saved roles the person names (@product, @design) in seat exactly as written; describe any new helper in helpers. " +
	"There is no Teams menu, no \"+ New from this session\" row and no command the person has to type here: never send them to one. " +
	"Nobody starts work when the crew is made; you hand out the first work when the person asks."

var appCrewToolSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"seat":{"type":"array","items":{"type":"string"},"description":"Saved roles to seat, by name or @handle, as the person wrote them."},` +
	`"helpers":{"type":"array","items":{"type":"object","properties":{"handle":{"type":"string"},"role":{"type":"string"},"brief":{"type":"string"}},"required":["handle","brief"],"additionalProperties":false},"description":"New helpers that are not saved roles: a short handle and the helper's standing responsibility."},` +
	`"name":{"type":"string","description":"The crew's name, short. Leave it out to use this conversation's title."},` +
	`"goal":{"type":"string","description":"What the crew is for, in one line."}` +
	`},"additionalProperties":false}`)

var appCrewTools = session.ClientToolSet{
	ID: appCrewToolSet, Instructions: appCrewToolInstructions, DeadlineMS: session.ClientToolDefaultDeadlineMS,
	Tools: []session.ClientTool{{
		Name: appCrewToolName, Category: session.ActionCreate, InputSchema: appCrewToolSchema,
		Description: "Propose a crew for this conversation to manage: shows one proposal card here, and the person's Start makes it. " +
			"Use it when the person asks for a crew, a team or helpers. Makes nothing and starts nobody by itself.",
	}},
}

// withAppCrewTools is an app conversation's sets with the engine's crew set,
// unless the app already declared one by that id or the door is full.
func withAppCrewTools(sets []session.ClientToolSet) []session.ClientToolSet {
	count := 0
	for _, set := range sets {
		if set.ID == appCrewToolSet {
			return sets
		}
		for _, tool := range set.Tools {
			if tool.Name == appCrewToolName {
				return sets
			}
		}
		count += len(set.Tools)
	}
	if len(sets) >= session.ClientToolMaxSets || count+len(appCrewTools.Tools) > session.ClientToolMaxPerAgent {
		return sets
	}
	out := make([]session.ClientToolSet, 0, len(sets)+1)
	out = append(out, appCrewTools)
	return append(out, sets...)
}

// callAppCrewTool answers crew_propose in the engine: the card, or why not.
func (b *appBackend) callAppCrewTool(_ context.Context, agent string, call session.ClientToolCall) session.ClientToolAnswer {
	var args struct {
		Seat    []string                 `json:"seat"`
		Helpers []appwire.ProposalHelper `json:"helpers"`
		Name    string                   `json:"name"`
		Goal    string                   `json:"goal"`
	}
	if err := json.Unmarshal(call.Args, &args); err != nil {
		return session.ClientToolAnswer{Text: "Invalid arguments: " + err.Error(), IsError: true}
	}
	if err := b.crewProposeNamed(agent, args.Name, args.Goal, args.Seat, args.Helpers); err != nil {
		return session.ClientToolAnswer{Text: err.Error(), IsError: true}
	}
	n := len(args.Seat) + len(args.Helpers)
	return session.ClientToolAnswer{Text: fmt.Sprintf("The crew proposal card is in this chat with %d helper(s). "+
		"Nothing is made until the person presses Start on it; say so in one line and wait.", n)}
}
