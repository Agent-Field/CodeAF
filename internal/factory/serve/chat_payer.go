package serve

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── WHO PAYS FOR A CHAT ────────────────────────────────────────────────────
//
// GET /v1/me/chat-payer answers, before a person types, who pays for the chat
// they are in or about to start, and what stops it now:
//
//	?project=<id>        a project chat in that project
//	(nothing)            a project chat in the caller's own space
//	?coding=1[&chat=hs_] a coding (hosted) chat, a new one when chat is absent
//
// Every sentence is the one the chat itself would say when refused, read from
// the same checks in the same order (agentCannot for a project chat, the model
// door's admit for a coding chat). The organization's cap is never shown as a
// number: its refusal is the only thing a member learns of it. A project's
// limit is shown only to someone who can already read it (GET
// /v1/workstreams/{id}/limits is open to anyone who can see the project). A
// coding chat's model is chosen where the chat runs, so this server leaves it
// out rather than guess.
//
// Bots are refused: the answer is about the person asking, their own limit
// and key. Guests ask only about the projects they were invited to.

const chatPayerSignIn = "Who pays for a chat is someone's; sign in first"

func (h *Handler) getChatPayer(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	if isBotCall(r) {
		h.fail(w, http.StatusForbidden, "a bot does not pay for chats; ask as the person who made it")
		return
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	person := factory.NormalizeHandle(v.Handle)
	if person == "" {
		h.fail(w, http.StatusForbidden, chatPayerSignIn)
		return
	}
	q := r.URL.Query()
	project, chat := strings.TrimSpace(q.Get("project")), strings.TrimSpace(q.Get("chat"))
	coding := q.Get("coding") == "1"
	if coding && project != "" {
		h.fail(w, http.StatusUnprocessableEntity, "a hosted chat is asked about on its own, not in a project")
		return
	}
	if project == "" && !v.Member {
		h.fail(w, http.StatusForbidden, guestRefusal)
		return
	}
	var out api.ChatPayer
	var in factory.OrgWorkstream
	var ok bool
	if coding {
		out, ok = h.codingChatPayer(w, r, v, person, chat)
	} else {
		out, in, ok = h.projectChatPayer(w, v, person, project, chat)
	}
	if !ok {
		return
	}
	out.Admins = h.limitRaisers(r, person, out.Limit, in)
	h.write(w, http.StatusOK, out)
}

// projectChatPayer is a project chat's payer: always the organization's key,
// counted against the caller's own limit in their space and against the
// project's limit, when it has one, in a project.
func (h *Handler) projectChatPayer(w http.ResponseWriter, v wsViewer, person, project, chat string) (api.ChatPayer, factory.OrgWorkstream, bool) {
	var ws factory.OrgWorkstream
	if project == "" {
		space, err := h.ensureSpace(person)
		if h.failed(w, err) {
			return api.ChatPayer{}, ws, false
		}
		ws = space
	} else {
		found, ok, err := h.config.Store.Workstream(project)
		if h.failed(w, err) {
			return api.ChatPayer{}, ws, false
		}
		if !ok || !v.canSee(found) {
			h.fail(w, http.StatusNotFound, errWorkstreamGone.Error())
			return api.ChatPayer{}, ws, false
		}
		ws = found
	}
	if chat != "" {
		var ok bool
		if chat, ok = h.chatOf(w, ws, person, chat); !ok {
			return api.ChatPayer{}, ws, false
		}
	}
	out := api.ChatPayer{Kind: api.ChatPayerProject, Key: api.ChatPayerKeyOrg}
	seat := agentSeat{ws.ID, person, chat}
	if out.Model = h.chatModel(seat); out.Model == "" {
		out.Model, _ = h.serverModel(ws, v, seat)
	}
	// A person's own chat runs here whatever runs Afi's pane, started or not.
	_, out.Cannot = h.agentCannotOn(ws, v, chat, true)
	month := h.clock().UTC().Format(scopeMonth)
	switch {
	case ws.Space:
		limit, spent := h.spaceMonth(ws.ID)
		out.Limit = &api.ChatPayerLimit{Of: api.ChatPayerOfYou, LimitUSD: limit, SpentUSD: roundCents(spent), Month: month, AtLimit: spent >= limit}
	case ws.MonthlyLimitUSD != nil:
		spent, err := h.projectMonthlySpend(ws, h.clock().UTC())
		if h.failed(w, err) {
			return api.ChatPayer{}, ws, false
		}
		limit := *ws.MonthlyLimitUSD
		out.Limit = &api.ChatPayerLimit{Of: api.ChatPayerOfProject, LimitUSD: limit, SpentUSD: roundCents(spent), Month: month, AtLimit: spent >= limit}
	}
	return out, ws, true
}

// codingChatPayer is a coding chat's payer: the caller's own key when they
// stored one, else the organization's, counted against the caller's own
// monthly limit. Its refusals are the model door's, in the door's order
// (modelRegistry.admit, then the key).
func (h *Handler) codingChatPayer(w http.ResponseWriter, r *http.Request, v wsViewer, person, chat string) (api.ChatPayer, bool) {
	if !h.requireVerb(w, h.config.Hosted != nil) {
		return api.ChatPayer{}, false
	}
	if chat != "" {
		if !hostedIDForm.MatchString(chat) {
			hostedNoSuchChatWrite(w)
			return api.ChatPayer{}, false
		}
		// Only the chat's owner pays for it: anyone else is answered as if
		// it were not there.
		found, ok := h.resolveHostedChat(w, r, chat, v)
		if !ok {
			return api.ChatPayer{}, false
		}
		if found.owner != person {
			hostedNoSuchChatWrite(w)
			return api.ChatPayer{}, false
		}
	}
	space, err := h.ensureSpace(person)
	if h.failed(w, err) {
		return api.ChatPayer{}, false
	}
	out := api.ChatPayer{Kind: api.ChatPayerCoding, Key: api.ChatPayerKeyOrg}
	limit, spent := h.spaceMonth(space.ID)
	out.Limit = &api.ChatPayerLimit{Of: api.ChatPayerOfYou, LimitUSD: limit, SpentUSD: roundCents(spent), Month: h.clock().UTC().Format(scopeMonth), AtLimit: spent >= limit}
	_, own, keyErr := h.chooseHostedModelKey(person)
	if own || keyErr != nil {
		// An own key that cannot be opened is still the one the chat would
		// use: it pauses, never falls back to the organization's.
		out.Key = api.ChatPayerKeyOwn
	}
	if chat != "" {
		capUSD, err := h.hostedSessionCap()
		if err != nil {
			out.Cannot = hostedLimitCheck
			return out, true
		}
		chatSpent, err := h.config.Store.ChatSpend(space.ID, "hosted:"+chat)
		switch {
		case err != nil:
			out.Cannot = hostedLimitCheck
		case chatSpent >= capUSD:
			out.Cannot = fmt.Sprintf(hostedChatLimit, limitMoney(capUSD))
		}
		if out.Cannot != "" {
			return out, true
		}
	}
	if spent >= limit {
		out.Cannot = fmt.Sprintf(hostedMonthLimit, limitMoney(limit))
	} else if err := h.checkOrgMonthlyCap(0); err != nil {
		_, out.Cannot = orgMonthlyCapRefused(err)
	} else if keyErr != nil {
		out.Cannot = hostedOwnKey
	}
	return out, true
}

// limitRaisers are who can raise the limit the answer names, by handle,
// sorted, the caller left out: the people a member at a limit is sent to, so
// it names only someone the server would let raise it.
//
//   - The caller's own monthly limit is one figure for every person's space,
//     and only the operator sets it (putMySpaceLimit), as only the operator
//     reads or raises anything else the whole organization spends. A member
//     named an administrator names people's roles and cannot raise it.
//   - A project's limit is set by whoever may edit the project
//     (projectScopeLimit): its owner, and the operator when the policy lets
//     the operator edit it.
func (h *Handler) limitRaisers(r *http.Request, caller string, limit *api.ChatPayerLimit, project factory.OrgWorkstream) []string {
	out := []string{}
	add := func(handle string) {
		handle = factory.NormalizeHandle(handle)
		if handle != "" && handle != caller && !slices.Contains(out, handle) {
			out = append(out, handle)
		}
	}
	operator := factory.NormalizeHandle(h.operatorLogin(r))
	if limit == nil || limit.Of != api.ChatPayerOfProject {
		add(operator)
		return out
	}
	if project.Owner.Kind == api.OwnerPerson {
		add(project.Owner.ID)
	}
	if operator != "" {
		v := h.viewerOf(operator)
		v.Operator = true
		if v.canWrite(project) {
			add(operator)
		}
	}
	slices.Sort(out)
	return out
}
