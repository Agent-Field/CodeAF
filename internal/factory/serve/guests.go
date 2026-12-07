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
// projects themselves (guestPathAllowed); everything else is refused here,
// before any handler runs. A person who is also a member by another link is a
// member, not a guest.

const guestRefusal = "A guest reaches only the projects they were invited to."

// isGuest says handle joined only as a guest.
func (h *Handler) isGuest(handle string) bool {
	handle = factory.NormalizeHandle(handle)
	if handle == "" {
		return false
	}
	// Guest rows are few; the member list is read only for a guest joiner.
	for _, tok := range h.tokenRows() {
		if tok.Invite == nil || !tok.Invite.Guest || tok.Revoked {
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

// guestPathAllowed is the whole of what a guest may ask for: who they are,
// the project list (filtered by what is shared with them), and a project's
// own routes, whose handlers check the project's shares.
func guestPathAllowed(method, p string) bool {
	switch {
	case p == "/v1/about", p == "/v1/me", strings.HasPrefix(p, "/v1/me/"):
		return true
	case p == "/v1/workstreams" && method == http.MethodGet:
		return true
	case strings.HasPrefix(p, "/v1/workstreams/"), strings.HasPrefix(p, "/v1/searchref/workstreams/"):
		return true
	}
	return false
}
