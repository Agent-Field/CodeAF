package serve

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func orgTeamResourceCaps() map[string]bool {
	return map[string]bool{
		"roles": true, "skills": true, "orders": true,
		"collections": true, "repos": true, "pipelines": true, "triggers": true,
	}
}

func (h *Handler) orgTeamResourcesRead(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator && !slices.Contains(team.Members, v.Handle) {
		h.fail(w, http.StatusForbidden, "only team members and the operator can read team resource policy")
		return
	}
	policy, err := h.config.Store.OrgTeamResourcePolicy(team.ID)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, factory.OrgTeamResources{Team: team.ID, Capabilities: orgTeamResourceCaps(), Effective: policy})
	}
}

func (h *Handler) orgTeamResourcesWrite(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return
	}
	if !v.Operator {
		h.fail(w, http.StatusForbidden, "only the operator can change team resource policy")
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var changes map[string][]string
	if !h.decode(w, r, &changes, false) {
		return
	}
	if len(changes) == 0 {
		h.fail(w, http.StatusUnprocessableEntity, "send a team resource change")
		return
	}
	caps := orgTeamResourceCaps()
	for kind, ids := range changes {
		if !caps[kind] || len(ids) > 500 {
			h.fail(w, http.StatusUnprocessableEntity, "resource kind is unavailable or has too many IDs")
			return
		}
		if len(ids) > 0 {
			known, err := h.teamResourceIDs(r, v, team.ID, kind, ids)
			if h.failed(w, err) {
				return
			}
			for _, id := range ids {
				if !known[id] {
					h.fail(w, http.StatusUnprocessableEntity, "resource ID is outside the team's available resources")
					return
				}
			}
			slices.Sort(ids)
			changes[kind] = slices.Compact(ids)
		}
	}
	clearPhase(w)
	saved, err := h.config.Store.PatchOrgTeamResourcePolicy(team.ID, revision, changes)
	if errors.Is(err, store.ErrOrgTeamResourcesRevision) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, factory.OrgTeamResources{Team: team.ID, Capabilities: caps, Effective: saved})
	}
}

// Only objects the operator may see are eligible. Roles must also be on
// the organization roster. Orders must belong to a project the team owns.
func (h *Handler) teamResourceIDs(r *http.Request, v Viewer, team, kind string, wanted []string) (map[string]bool, error) {
	out := make(map[string]bool)
	switch kind {
	case "collections":
		rows, err := h.config.Store.OrgTeamCollections(team, false)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = true
		}
	case "roles":
		agents, err := h.config.Store.OrgAgents()
		if err != nil {
			return nil, err
		}
		for id, agent := range agents {
			if agent.Roster == factory.AgentRosterOrg {
				out[id] = true
			}
		}
	case "skills":
		skills, err := h.provisionedSkills()
		if err != nil {
			return nil, err
		}
		for _, skill := range skills {
			out[skill.ID] = true
		}
	case "repos", "pipelines":
		repos, err := h.config.Store.Repos()
		if err != nil {
			return nil, err
		}
		for _, repo := range repos {
			if !h.repoVisible(r, repo) {
				continue
			}
			key := factory.OrgRepositoryResourceID(repo)
			if kind == "repos" {
				out[key] = true
				continue
			}
			for _, id := range wanted {
				prefix, name, ok := strings.Cut(id, ":")
				if !ok || prefix != key || name == "" || name == "pr" || name == "ci" {
					continue
				}
				if name == "default" {
					out[id] = true
					continue
				}
				if h.seam.RecipeAt == nil {
					continue
				}
				recipe, _, dir, err := h.seam.RecipeAt(repo)
				if err != nil {
					return nil, err
				}
				stages := recipe.Named(name)
				if h.config.Pipeline != nil {
					file, err := h.config.Pipeline(r.Context(), repo, dir)
					if err != nil {
						return nil, err
					}
					stages = file.Named(name)
				}
				out[id] = len(stages) > 0
			}
		}
	case "triggers":
		projects, err := h.config.Store.Workstreams()
		if err != nil {
			return nil, err
		}
		for _, ws := range projects {
			if ws.Owner.Kind != factory.ShareToTeam || ws.Owner.ID != team || !v.canSee(ws) {
				continue
			}
			for _, id := range ws.Jobs {
				job, err := h.config.Store.GetSaved(id)
				if err != nil {
					return nil, err
				}
				if source, _, ok := factory.SourceKey(job); ok {
					out[source] = true
				}
			}
		}
	case "orders":
		projects, err := h.config.Store.Workstreams()
		if err != nil {
			return nil, err
		}
		for _, ws := range projects {
			if ws.Owner.Kind != factory.ShareToTeam || ws.Owner.ID != team || !v.canSee(ws) {
				continue
			}
			orders, err := h.config.Store.WorkstreamOrders(ws.ID)
			if err != nil {
				return nil, err
			}
			for _, order := range orders {
				out[order.ID] = true
			}
		}
	}
	return out, nil
}

func (h *Handler) projectTeamResourcePolicy(ws factory.OrgWorkstream) (factory.OrgTeamResourcePolicy, error) {
	if ws.Owner.Kind != factory.ShareToTeam || h.config.Store == nil {
		return factory.OrgTeamResourcePolicy{}, nil
	}
	return h.config.Store.OrgTeamResourcePolicy(ws.Owner.ID)
}

func (h *Handler) teamResourceRefused(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrOrgTeamResourceDenied) {
		h.fail(w, http.StatusForbidden, err.Error())
		return true
	}
	return h.failed(w, err)
}
