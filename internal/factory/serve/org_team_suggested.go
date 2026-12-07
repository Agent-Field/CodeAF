package serve

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// readTeamSuggestedProjects answers the projects a team's people already
// work in that the team is not in, most team members first (FL6). Only
// projects the caller may see are read.
func (h *Handler) readTeamSuggestedProjects(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, teamSuggestedProjects(team, all, v.canSee))
}

func teamSuggestedProjects(team store.Team, all factory.OrgWorkstreams, see func(factory.OrgWorkstream) bool) factory.OrgTeamSuggestedProjects {
	out := factory.OrgTeamSuggestedProjects{Team: team.ID, Projects: []factory.OrgTeamSuggestedProject{}}
	member := func(handle string) bool { return slices.Contains(team.Members, factory.NormalizeHandle(handle)) }
	type ranked struct {
		p  factory.OrgTeamSuggestedProject
		ws factory.OrgWorkstream
	}
	var found []ranked
	for _, ws := range all {
		if ws.Space || ws.ArchivedAt != nil || !see(ws) || (ws.Owner.Kind == factory.ShareToTeam && ws.Owner.ID == team.ID) {
			continue
		}
		shared := false
		var ev []factory.OrgTeamSuggestedEvidence
		seen := map[string]bool{}
		note := func(handle, as, role string) {
			handle = factory.NormalizeHandle(handle)
			if handle == "" || !member(handle) {
				return
			}
			ev = append(ev, factory.OrgTeamSuggestedEvidence{Handle: handle, As: as, Role: role})
			seen[handle] = true
		}
		if ws.Owner.Kind == factory.ShareToPerson {
			note(ws.Owner.ID, "owner", "")
		}
		note(ws.Steward, "steward", "")
		note(ws.CreatedBy, "creator", "")
		for _, s := range ws.Shares {
			switch s.Kind {
			case factory.ShareToTeam:
				shared = shared || s.ID == team.ID
			case factory.ShareToPerson:
				note(s.ID, "shared", s.Role)
			}
		}
		if shared || len(seen) == 0 {
			continue
		}
		found = append(found, ranked{factory.OrgTeamSuggestedProject{ID: ws.ID, Name: ws.Name, Purpose: ws.Purpose, Members: len(seen), Evidence: ev}, ws})
	}
	slices.SortFunc(found, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(b.p.Members, a.p.Members), b.ws.UpdatedAt.Compare(a.ws.UpdatedAt), cmp.Compare(a.p.ID, b.p.ID))
	})
	for i, f := range found {
		if i == factory.OrgTeamSuggestedMost {
			break
		}
		out.Projects = append(out.Projects, f.p)
	}
	return out
}
