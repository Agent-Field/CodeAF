package appwire

import (
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgTeamSuggest advertises read-only drafts from project memberships.
const FeatureOrgTeamSuggest = "org.teams.suggest"

// OrgTeamSuggestionEvidence records the project access that led to a draft.
type OrgTeamSuggestionEvidence struct {
	Project string `json:"project"`
	Person  string `json:"person"`
	Role    string `json:"role"`
}

// OrgTeamSuggestion is a draft name and membership for the team creation form.
type OrgTeamSuggestion struct {
	Name     string                      `json:"name"`
	People   []string                    `json:"people"`
	Projects []string                    `json:"projects"`
	Evidence []OrgTeamSuggestionEvidence `json:"evidence"`
}

type orgTeamSuggestions struct {
	Suggestions []OrgTeamSuggestion `json:"suggestions"`
}

func init() {
	methods[FeatureOrgTeamSuggest] = typed(func(e Engine, p OrgConn) (*orgTeamSuggestions, error) {
		o, err := factoryOrgOf(e, FeatureOrgTeamSuggest)
		if err != nil {
			return nil, err
		}
		id, err := p.id()
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var projects OrgWorkstreams
		if err := o.FactoryOrgCall(ctx, id, OrgRequest{Method: http.MethodGet, Path: "/v1/workstreams", TaskCrewDoer: p.TaskCrewDoer}, &projects); err != nil {
			return nil, err
		}
		out := &orgTeamSuggestions{Suggestions: []OrgTeamSuggestion{}}
		if len(projects.Workstreams) == 0 {
			return out, nil
		}
		var directory api.People
		if err := o.FactoryOrgCall(ctx, id, OrgRequest{Method: http.MethodGet, Path: "/v1/people", TaskCrewDoer: p.TaskCrewDoer}, &directory); err != nil {
			return nil, err
		}
		members := make(map[string]bool, len(directory.People))
		for _, person := range directory.People {
			members[person.Handle] = true
		}
		for _, project := range projects.Workstreams {
			if project.MyRole == "" || project.Space || project.ArchivedAt != "" {
				continue
			}
			roles := map[string]string{}
			for _, share := range project.Shares {
				if share.Kind == factory.ShareToPerson && members[share.ID] && (share.Role == factory.RoleEdit || share.Role == factory.RoleFull) {
					roles[share.ID] = share.Role
				}
			}
			if project.Owner.Kind == factory.ShareToPerson && members[project.Owner.ID] {
				roles[project.Owner.ID] = "owner"
			}
			if len(roles) < 2 {
				continue
			}
			draft := OrgTeamSuggestion{Name: project.Name, Projects: []string{project.ID}, People: make([]string, 0, len(roles))}
			for id := range roles {
				draft.People = append(draft.People, id)
			}
			slices.Sort(draft.People)
			for _, id := range draft.People {
				draft.Evidence = append(draft.Evidence, OrgTeamSuggestionEvidence{Project: project.ID, Person: id, Role: roles[id]})
			}
			out.Suggestions = append(out.Suggestions, draft)
			if len(out.Suggestions) == 10 {
				break
			}
		}
		return out, nil
	})
}
