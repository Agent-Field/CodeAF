package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── PROJECT-ONLY GUESTS ────────────────────────────────────────────────────
//
// A guest joined through an invite marked guest (tokens.Invite.Guest). They
// are not a member (memberList skips their row), so the access core gives
// them nothing the organization grants to members: no Org visibility, no "*"
// shares, no teams. They see what is shared with them by name. And whatever a
// route would allow a signed-in person, a guest reaches only the routes of the
// projects themselves (guestRouteAllowed); everything else is refused here,
// before any handler runs. A person who is also a member by another link is a
// member, not a guest.

const guestRefusal = "A guest reaches only the projects they were invited to."

// isGuest says handle joined only as a guest.
func (h *Handler) isGuest(handle string) bool {
	handle = factory.NormalizeHandle(handle)
	if handle == "" {
		return false
	}
	// Revoking a counted link stops new joins. Only removing the person ends their join.
	for _, tok := range h.tokenRows() {
		if tok.Invite == nil || !tok.Invite.Guest {
			continue
		}
		for _, j := range tok.Members() {
			if j.Removed.IsZero() && factory.NormalizeHandle(j.Profile.Handle) == handle {
				return !h.isMember(handle)
			}
		}
	}
	return false
}

// Match the registered pattern so a collection operation cannot stand in for
// a project id. The project handlers check the shares on that project.
func (h *Handler) guestRouteAllowed(r *http.Request) bool {
	_, pattern := h.mux.Handler(r)
	p := strings.TrimPrefix(pattern, r.Method+" ")
	method := r.Method
	switch {
	case p == "/v1/about", p == "/v1/me", strings.HasPrefix(p, "/v1/me/"):
		return true
	case p == "/v1/workstreams", p == "/v1/workstreams/chat-counts":
		return method == http.MethodGet
	case p == "/v1/workstreams/{id}/requests":
		return false
	case p == "/v1/workstreams/{id}", strings.HasPrefix(p, "/v1/workstreams/{id}/"):
		return true
	case p == "/v1/searchref/workstreams/{id}", strings.HasPrefix(p, "/v1/searchref/workstreams/{id}/"):
		return method == http.MethodGet
	// A page of their project opens through its project's shares (pageDocAccess),
	// and presence asks the same of its item. A guest is never a member, so an
	// organization-wide share reaches neither. The feature list names no data.
	case p == "/v1/docs/{rest...}":
		return true
	case p == "/v1/presence":
		return method == http.MethodPost
	case p == "/v1/features":
		return method == http.MethodGet
	}
	return false
}
