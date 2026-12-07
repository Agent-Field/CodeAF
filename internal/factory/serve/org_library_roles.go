package serve

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/google/uuid"
)

func (h *Handler) orgLibraryRoleRoutes() {
	h.route("/v1/library/roles", map[string]http.HandlerFunc{http.MethodGet: h.listOrgLibraryRoles, http.MethodPost: h.shareOrgLibraryRole})
}

func (h *Handler) orgRoleCaller(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return v, false
	}
	if v.Agent != nil || (!v.Member && !v.Operator) {
		h.fail(w, http.StatusForbidden, "sign in as an organization member to use its role catalog")
		return v, false
	}
	return v, true
}

func (h *Handler) listOrgLibraryRoles(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.orgRoleCaller(w, r); !ok {
		return
	}
	roles, err := h.config.Store.OrgLibraryRoles()
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.OrgLibraryRoles{Roles: roles})
}

func (h *Handler) shareOrgLibraryRole(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	var p api.OrgLibraryRoleSpec
	if !h.decode(w, r, &p, false) {
		return
	}
	p.Name, p.Instructions, p.Model = strings.TrimSpace(p.Name), strings.TrimSpace(p.Instructions), strings.TrimSpace(p.Model)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 200 || strings.ContainsFunc(p.Name, unicode.IsControl) || len(p.Instructions) > 16000 || len(p.Model) > 512 {
		h.fail(w, http.StatusUnprocessableEntity, "invalid role name, instructions or model")
		return
	}
	if err := (appwire.RoleSetup{Effort: p.Effort, Posture: p.Posture, BudgetUSD: p.BudgetUSD}).Check(); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	role, err := h.config.Store.ShareOrgLibraryRole(api.OrgLibraryRole{ID: "role_" + uuid.NewString(), By: v.Handle, MadeAt: h.clock().UTC(), OrgLibraryRoleSpec: p}, 100)
	if errors.Is(err, store.ErrOrgLibraryRolesFull) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusCreated, role)
}
