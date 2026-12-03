package appwire

import (
	"context"
	"net/http"
	"net/url"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgTeamSuggest advertises read-only drafts from project memberships.
const FeatureOrgTeamSuggest = "org.teams.suggest"

// FeatureOrgTeamCollaboration is announced when org.teams.suggest drafts carry
// collaboration [{people, shared_threads, shared_tickets, last_at}] between
// their people and org.teams.teammates candidates carry evidence
// {shared_threads, shared_tickets, last_at} with the caller: what the factory
// counted between members with confirmed org.identity_links, over only the
// jobs the caller may read.
const FeatureOrgTeamCollaboration = "org.teams.collaboration"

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
	// Collaboration is the factory's evidence between two of People
	// (FeatureOrgTeamCollaboration); absent when it counted none or could
	// not say.
	Collaboration []factory.Collaboration `json:"collaboration,omitempty"`
}

type orgTeamSuggestions struct {
	Suggestions []OrgTeamSuggestion `json:"suggestions"`
}

// withCollaboration asks the factory once for the evidence between the drafts'
// people and gives each draft the pairs among its own. A factory that cannot
// say (an older one, a failed read) leaves the drafts as they are: unknown,
// never zero.
func withCollaboration(ctx context.Context, o FactoryOrg, conn string, crew bool, drafts []OrgTeamSuggestion) {
	people := []string{}
	for _, draft := range drafts {
		for _, person := range draft.People {
			if !slices.Contains(people, person) {
				people = append(people, person)
			}
		}
	}
	if len(people) < 2 || len(people) > factory.CollaborationMaxPeople {
		return
	}
	slices.Sort(people)
	params := url.Values{"people": people}
	var found factory.Collaborations
	if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/collaboration?" + params.Encode(), TaskCrewDoer: crew}, &found); err != nil {
		return
	}
	for i := range drafts {
		for _, pair := range found.Pairs {
			if len(pair.People) == 2 && slices.Contains(drafts[i].People, pair.People[0]) && slices.Contains(drafts[i].People, pair.People[1]) {
				drafts[i].Collaboration = append(drafts[i].Collaboration, pair)
			}
		}
	}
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
		withCollaboration(ctx, o, id, p.TaskCrewDoer, out.Suggestions)
		return out, nil
	})
}
