package serve

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── OUTSIDE-ACCOUNT LINKS: /v1/people/{handle}/identity-links ───────────────
//
// WHO MAY DO WHAT is fixed here and nowhere looser:
//
//   - start and confirm: the member themself, signed in as a person. Nobody
//     else, the operator and every agent included, may start or confirm a
//     link for them: a link is a person's own claim, proven from the account.
//   - list and revoke: the member, or the operator signed in as a person (the
//     same reach the operator has over a member's sign-ins). An agent reads
//     no one's links.
//
// The proof itself never comes through this route: it arrives from the
// provider's own source ([store.Store.ProveIdentityLink]).

func (h *Handler) identityLinkTarget(w http.ResponseWriter, r *http.Request, ownerOnly bool) (string, bool) {
	if !h.requireVerb(w, h.spacesServed()) {
		return "", false
	}
	handle := factory.NormalizeHandle(r.PathValue("handle"))
	if !personHandle.MatchString(handle) {
		h.fail(w, http.StatusUnprocessableEntity, "invalid person handle")
		return "", false
	}
	self := h.signedInMember(r, handle)
	_, agent := agentCallOf(r)
	operator := !agent && !isBotCall(r) && h.isOperator(r)
	switch {
	case self:
	case ownerOnly:
		h.fail(w, http.StatusForbidden, "only the person can link their own account")
		return "", false
	case !operator:
		h.fail(w, http.StatusForbidden, "only the person or the operator can see or revoke their account links")
		return "", false
	}
	if !h.isMember(handle) {
		h.fail(w, http.StatusNotFound, "person not found")
		return "", false
	}
	return handle, true
}

func (h *Handler) identityLinks(w http.ResponseWriter, r *http.Request) {
	handle, ok := h.identityLinkTarget(w, r, r.Method == http.MethodPost)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		links, err := h.config.Store.IdentityLinks(handle, h.now())
		if !h.failed(w, err) {
			h.write(w, http.StatusOK, factory.IdentityLinks{Links: links})
		}
		return
	}
	var body struct {
		Provider string `json:"provider"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if !slices.Contains(factory.IdentityLinkProviders, provider) {
		h.fail(w, http.StatusUnprocessableEntity, "codeaf can prove a Slack account only: no other source tells codeaf who sent a message")
		return
	}
	started, err := h.config.Store.StartIdentityLink(handle, provider, h.now())
	if errors.Is(err, store.ErrIdentityLinkExists) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if !h.failed(w, err) {
		h.write(w, http.StatusCreated, started)
	}
}

func (h *Handler) confirmIdentityLink(w http.ResponseWriter, r *http.Request) {
	handle, ok := h.identityLinkTarget(w, r, true)
	if !ok {
		return
	}
	saved, err := h.config.Store.ConfirmIdentityLink(handle, r.PathValue("id"), h.now())
	switch {
	case errors.Is(err, store.ErrIdentityLinkMissing):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrIdentityLinkUnproven), errors.Is(err, store.ErrIdentityLinkExpired), errors.Is(err, store.ErrIdentityAccountTaken):
		h.fail(w, http.StatusConflict, err.Error())
	case !h.failed(w, err):
		h.write(w, http.StatusOK, saved)
	}
}

func (h *Handler) revokeIdentityLink(w http.ResponseWriter, r *http.Request) {
	handle, ok := h.identityLinkTarget(w, r, false)
	if !ok {
		return
	}
	err := h.config.Store.RevokeIdentityLink(handle, r.PathValue("id"))
	if errors.Is(err, store.ErrIdentityLinkMissing) {
		h.fail(w, http.StatusNotFound, err.Error())
		return
	}
	if !h.failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// authorHandlesIn names the member behind each job's outside author whose
// link to that account is confirmed. The links are read once per answer,
// and only when a job has an account to look up. A job is read by those who
// may read it already; the handle adds only who, among its members, said it.
func (h *Handler) authorHandlesIn(jobs []api.Job, items []factory.Item) {
	if h.config.Store == nil || !slices.ContainsFunc(items, func(it factory.Item) bool { return it.AuthorAccount != "" }) {
		return
	}
	linked, err := h.config.Store.IdentityLinkedAccounts()
	if err != nil || len(linked) == 0 {
		return
	}
	for i := range jobs {
		if i < len(items) && items[i].AuthorAccount != "" {
			jobs[i].AuthorHandle = linked[items[i].AuthorAccount]
		}
	}
}

// peopleCollaboration answers the collaboration evidence between the people
// asked about, counted over THE CALLER'S OWN VIEW of the floor: the
// repositories and projects they may read ([Handler.forViewer]) with
// repositories that are off left out, exactly as the queue shows it. A job
// the caller cannot read counts for nobody. with_me=1 keeps only the
// caller's own pairs.
func (h *Handler) peopleCollaboration(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.seam.Load != nil) {
		return
	}
	query := r.URL.Query()
	people := query["people"]
	if len(people) > factory.CollaborationMaxPeople {
		h.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("ask about at most %d people at once", factory.CollaborationMaxPeople))
		return
	}
	me := ""
	if query.Get("with_me") == "1" {
		handle, err := h.callerHandle(r)
		if h.failed(w, err) {
			return
		}
		me = factory.NormalizeHandle(handle)
	}
	out := factory.Collaborations{Me: me, Pairs: []factory.Collaboration{}}
	if h.config.Store == nil || (query.Get("with_me") == "1" && me == "") {
		h.write(w, http.StatusOK, out)
		return
	}
	s, err := h.seam.Load()
	if h.failed(w, err) {
		return
	}
	s, _, _ = h.forViewer(r, s)
	sw, err := h.repoSwitch()
	if h.failed(w, err) {
		return
	}
	s = onlyOn(s, sw)
	if h.authFailed(w, r) {
		return
	}
	linked, err := h.config.Store.IdentityLinkedAccounts()
	if h.failed(w, err) {
		return
	}
	out.Pairs = factory.CollaborationAmong(s.Items, linked, people, me)
	h.write(w, http.StatusOK, out)
}
