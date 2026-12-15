package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── AN ORGANIZATION MEMBER'S ROLE ──────────────────────────────────────────
//
// The owner names an administrator, and an administrator names another
// member's role. A role is one word, "admin" or "member": it says who
// administers the organization, not what any one project allows. The owner's
// own role is "owner" and cannot be written. Only a signed-in person with
// administrator rights reaches the write — never the app's host key, never an
// open loopback peer, and never a member who is not an administrator.

const (
	roleOwner  = "owner"
	roleAdmin  = "admin"
	roleMember = "member"
	roleGuest  = "guest"
)

// personRole writes one member's role.
func (h *Handler) personRole(w http.ResponseWriter, r *http.Request) {
	handle := factory.NormalizeHandle(r.PathValue("handle"))
	if !personHandle.MatchString(handle) {
		h.fail(w, http.StatusUnprocessableEntity, "person handle must be a GitHub handle")
		return
	}
	if h.config.Store == nil {
		h.fail(w, http.StatusNotFound, "this server keeps no member roles")
		return
	}
	if !h.isMember(handle) {
		h.fail(w, http.StatusNotFound, "that person is not in this organization")
		return
	}
	actor, ok := h.roleAdministrator(r)
	if !ok {
		h.fail(w, http.StatusForbidden, "only a signed-in administrator can change a member's role")
		return
	}
	if handle == factory.NormalizeHandle(h.operatorLogin(r)) {
		h.fail(w, http.StatusUnprocessableEntity, "the owner's role changes only with the owner")
		return
	}
	if handle == actor {
		h.fail(w, http.StatusUnprocessableEntity, "you cannot change your own role")
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	role := strings.ToLower(strings.TrimSpace(body.Role))
	if role != roleAdmin && role != roleMember {
		h.fail(w, http.StatusUnprocessableEntity, "a member's role is admin or member")
		return
	}
	clearPhase(w)
	saved, err := h.config.Store.SetPersonRole(handle, role, actor, h.now())
	if h.failed(w, err) {
		return
	}
	detail := "@" + handle + " is a " + role
	if role == roleAdmin {
		detail = "@" + handle + " is an administrator"
	}
	if err := h.accountEvent(r, handle, actor, "changed role", detail, true); err != nil {
		h.failed(w, err)
		return
	}
	h.write(w, http.StatusOK, api.Person{Factory: h.factory, Handle: handle, Role: saved.Role})
}

// roleOf is the wire role of one member: admin or member. The owner is the
// person whose row says operator, as it always did.
func (h *Handler) roleOf(handle string) string {
	if h.config.Store == nil {
		return roleMember
	}
	roles, _ := h.config.Store.PersonRoles()
	return memberRole(roles, handle)
}

func memberRole(roles map[string]factory.PersonRole, handle string) string {
	if saved := roles[factory.NormalizeHandle(handle)]; saved.Role == roleAdmin {
		return roleAdmin
	}
	return roleMember
}

// roleAdministrator requires a live session belonging to the owner or a named administrator.
func (h *Handler) roleAdministrator(r *http.Request) (string, bool) {
	session, ok := h.credential(r)
	if !ok || session.profile == nil || session.id == session.tokenID {
		return "", false
	}
	handle := factory.NormalizeHandle(session.profile.Handle)
	if handle == "" {
		return "", false
	}
	if handle == factory.NormalizeHandle(h.operatorLogin(r)) || h.isStoredAdmin(handle) {
		return handle, true
	}
	return "", false
}

func (h *Handler) isStoredAdmin(handle string) bool {
	if h.config.Store == nil {
		return false
	}
	roles, err := h.config.Store.PersonRoles()
	if err != nil {
		return false
	}
	saved, ok := roles[factory.NormalizeHandle(handle)]
	return ok && saved.Role == roleAdmin
}

// personRoleWord is handle's organization role as GET /v1/me and add-on code
// redeem report it: "owner", "admin", "member" or "guest".
func (h *Handler) personRoleWord(r *http.Request, handle string) string {
	norm := factory.NormalizeHandle(handle)
	if norm != "" && h.isGuest(norm) {
		return roleGuest
	}
	if norm != "" && norm == factory.NormalizeHandle(h.operatorLogin(r)) {
		return roleOwner
	}
	if norm != "" && h.isStoredAdmin(norm) {
		return roleAdmin
	}
	return roleMember
}
