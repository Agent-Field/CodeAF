package serve

import (
	"net/http"
	"slices"
	"sort"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// listResourcePeople answers who is addressable in a resource the caller can
// view, from the same owner, shares and live grants listAccessGrants shows
// that caller.
func (h *Handler) listResourcePeople(w http.ResponseWriter, r *http.Request) {
	res, v, ok := h.findAccessResourceToManage(w, r)
	if !ok {
		return
	}
	now, p := v.acc.time(), v.acc.rules()
	data := v.acc.item(res.item)
	roles := map[string]string{}
	owner := ""
	put := func(handle, role string) {
		handle = factory.NormalizeHandle(handle)
		if handle == "" || !h.isMember(handle) {
			return
		}
		if _, held := roles[handle]; !held {
			roles[handle] = role
		}
	}
	var teams []string
	subject := func(kind, id, role string) {
		switch kind {
		case "person":
			put(id, role)
		case "team":
			teams = append(teams, id)
			roles["team:"+id] = role
		}
	}
	if data.OwnerKind == "person" {
		owner = factory.NormalizeHandle(data.OwnerID)
		put(owner, p.OwnerRole)
	}
	if !data.Private || data.Closed {
		for _, s := range data.Shares {
			subject(s.Kind, s.ID, s.Role)
		}
		for _, g := range data.Grants {
			if g.Live(now) {
				subject(g.Subject.Kind, g.Subject.ID, g.Role)
			}
		}
	}
	if len(teams) > 0 && h.config.Store != nil {
		if all, err := h.config.Store.Teams(); err == nil {
			for _, t := range all {
				if slices.Contains(teams, t.ID) {
					for _, m := range t.Members {
						put(m, roles["team:"+t.ID])
					}
				}
			}
		}
	}
	handles := make([]string, 0, len(roles))
	for handle := range roles {
		if len(handle) < 5 || handle[:5] != "team:" {
			handles = append(handles, handle)
		}
	}
	sort.Strings(handles)
	faces := h.signedInPeople(handles)
	out := api.ResourcePeople{People: make([]api.ResourcePerson, 0, len(handles))}
	for _, handle := range handles {
		face := faces[handle]
		out.People = append(out.People, api.ResourcePerson{Handle: handle, Name: face.Name, AvatarURL: face.AvatarURL, Role: roles[handle], Owner: handle == owner})
	}
	h.write(w, http.StatusOK, out)
}
