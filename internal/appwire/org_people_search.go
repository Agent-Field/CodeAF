package appwire

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureOrgPeopleSearch = "org.people.search"

type peopleSearchParams struct {
	OrgConn
	Query      string `json:"query"`
	Workstream string `json:"workstream,omitempty"`
}

type personRelatedHit struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	Workstream   string `json:"workstream"`
	Task         string `json:"task,omitempty"`
	Relationship string `json:"relationship"`
	Owner        string `json:"owner,omitempty"`
	Decider      string `json:"decider,omitempty"`
}

type peopleSearchHit struct {
	Handle    string             `json:"handle"`
	Name      string             `json:"name"`
	Presence  string             `json:"presence"`
	TimeZone  *string            `json:"time_zone"`
	LocalTime *string            `json:"local_time"`
	Related   []personRelatedHit `json:"related"`
}

type peopleSearchReply struct {
	People []peopleSearchHit `json:"people"`
}

func init() {
	methods[FeatureOrgPeopleSearch] = typed(searchOrgPeople)
}

func searchOrgPeople(e Engine, p peopleSearchParams) (*peopleSearchReply, error) {
	return searchOrgPeopleUsingWork(e, p, nil)
}

func searchOrgPeopleUsingWork(e Engine, p peopleSearchParams, work *api.WorkHome) (*peopleSearchReply, error) {
	o, err := factoryOrgOf(e, FeatureOrgPeopleSearch)
	if err != nil {
		return nil, err
	}
	conn, err := p.id()
	if err != nil {
		return nil, err
	}
	query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Query), "@"))
	if query == "" || len(query) > 256 || !noControl(query) {
		return nil, Errorf(CodeBadParams, "enter a person name or handle")
	}
	if p.Workstream != "" {
		if p.Workstream, err = orgSegment("workstream", p.Workstream); err != nil {
			return nil, err
		}
	}
	ctx, cancel := factoryCall()
	defer cancel()
	var directory api.People
	path := "/v1/people?query=" + url.QueryEscape(query)
	if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path}, &directory); err != nil {
		return nil, err
	}
	out := &peopleSearchReply{People: []peopleSearchHit{}}
	for _, person := range directory.People {
		if !strings.Contains(strings.ToLower(person.Handle), query) && !strings.Contains(strings.ToLower(person.Name), query) {
			continue
		}
		out.People = append(out.People, peopleSearchHit{
			Handle: person.Handle, Name: person.Name, Presence: person.Status, TimeZone: person.TimeZone, LocalTime: person.LocalTime,
			Related: []personRelatedHit{},
		})
	}
	if len(out.People) == 0 {
		return out, nil
	}
	var me api.Me
	if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/me"}, &me); err != nil {
		return nil, err
	}
	viewer := factory.NormalizeHandle(me.Handle)
	if viewer == "" {
		return nil, Errorf(CodeForbidden, "sign in as a person to search related work")
	}
	if work == nil {
		work = &api.WorkHome{}
		if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/work", TaskCrewDoer: p.TaskCrewDoer}, work); err != nil {
			return nil, err
		}
	}
	for i := range out.People {
		person := &out.People[i]
		person.Related = peopleRelatedWork(*work, p.Workstream, factory.NormalizeHandle(person.Handle), viewer)
	}
	return out, nil
}

func peopleRelatedWork(work api.WorkHome, scope, person, viewer string) []personRelatedHit {
	hits := []personRelatedHit{}
	for _, task := range work.Tasks {
		if scope != "" && scope != task.WS {
			continue
		}
		relationship := ""
		switch {
		case task.Owner.Kind == factory.TaskByPerson && factory.NormalizeHandle(task.Owner.ID) == person:
			relationship = "owner"
		case task.DoneBy.Kind == factory.TaskByPerson && factory.NormalizeHandle(task.DoneBy.ID) == person:
			relationship = "doer"
		}
		if relationship != "" {
			hits = append(hits, personRelatedHit{Kind: "task", ID: task.ID, Title: task.Title, Workstream: task.WS, Relationship: relationship})
		}
		if task.State != factory.TaskNeeds {
			continue
		}
		for _, ask := range factory.OpenAsks(task) {
			if ask.ID == "" || ask.By == nil || ask.By.Kind != factory.TaskByPerson || factory.NormalizeHandle(ask.By.ID) != person {
				continue
			}
			decider := factory.NormalizeHandle(factory.AskDecider(task, ask).ID)
			if decider == viewer {
				hits = append(hits, personRelatedHit{Kind: "ask", ID: ask.ID, Title: ask.Title, Workstream: task.WS, Task: task.ID, Relationship: "raised", Owner: task.Owner.ID, Decider: decider})
			}
		}
	}
	for _, ws := range work.Workstreams {
		if scope != "" && scope != ws.ID {
			continue
		}
		for _, member := range ws.People {
			if (member.Kind == api.MemberPerson && factory.NormalizeHandle(member.ID) == person) || slices.Contains(member.Members, person) {
				hits = append(hits, personRelatedHit{Kind: "workstream", ID: ws.ID, Title: ws.Name, Workstream: ws.ID, Relationship: "member"})
				break
			}
		}
	}
	return hits
}
