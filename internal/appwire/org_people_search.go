package appwire

import (
	"context"
	"encoding/json"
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
	Handle    string  `json:"handle"`
	Name      string  `json:"name"`
	Presence  string  `json:"presence"`
	TimeZone  *string `json:"time_zone"`
	LocalTime *string `json:"local_time"`
	openAsks  *int
	Related   []personRelatedHit `json:"related"`
}

type peopleSearchReply struct {
	People    []peopleSearchHit `json:"people"`
	Truncated bool              `json:"truncated,omitempty"`
}

func init() {
	methods[FeatureOrgPeopleSearch] = typed(searchOrgPeople)
}

func searchOrgPeople(e Engine, p peopleSearchParams) (out *peopleSearchReply, err error) {
	o, err := factoryOrgOf(e, FeatureOrgPeopleSearch)
	if err != nil {
		return nil, err
	}
	conn, err := p.id()
	if err != nil {
		return nil, err
	}
	ctx, cancel := factoryCall()
	defer cancel()
	if probe, ok := o.(interface {
		FactoryOrgSoloDirectory(context.Context, string) (bool, error)
	}); ok {
		solo, err := probe.FactoryOrgSoloDirectory(ctx, conn)
		if err != nil {
			return nil, err
		}
		if solo {
			if _, err := peopleSearchQuery(&p); err != nil {
				return nil, err
			}
			return &peopleSearchReply{People: []peopleSearchHit{}}, nil
		}
	}
	ctx, check, err := orgSearchScope(ctx, o, conn)
	if err != nil {
		return nil, err
	}
	defer checkOrgSearchReply(&out, &err, check)
	return searchOrgPeopleScoped(ctx, o, conn, p, "", true)
}

func peopleSearchQuery(p *peopleSearchParams) (string, error) {
	query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Query), "@"))
	if query == "" || len(query) > 256 || !noControl(query) {
		return "", Errorf(CodeBadParams, "enter a person name or handle")
	}
	if p.Workstream != "" {
		var err error
		if p.Workstream, err = orgSegment("workstream", p.Workstream); err != nil {
			return "", err
		}
	}
	return query, nil
}

func searchOrgPeopleScoped(ctx context.Context, o FactoryOrg, conn string, p peopleSearchParams, exact string, allowLegacy bool) (*peopleSearchReply, error) {
	query, err := peopleSearchQuery(&p)
	if err != nil {
		return nil, err
	}
	read := peopleReader(ctx, o, conn, allowLegacy)
	var directory api.People
	legacyPath := "/v1/people?query=" + url.QueryEscape(query)
	path := legacyPath
	if exact != "" {
		path = "/v1/people?handle=" + url.QueryEscape(exact)
	}
	if err := read(path, legacyPath, false, &directory); err != nil {
		return nil, err
	}
	out := &peopleSearchReply{People: []peopleSearchHit{}, Truncated: directory.Truncated}
	for _, person := range directory.People {
		if exact == "" && !strings.Contains(strings.ToLower(person.Handle), query) && !strings.Contains(strings.ToLower(person.Name), query) {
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
	if err := read("/v1/me", "/v1/me", false, &me); err != nil {
		return nil, err
	}
	viewer := factory.NormalizeHandle(me.Handle)
	if viewer == "" {
		return nil, Errorf(CodeForbidden, "sign in as a person to search related work")
	}
	slices.SortStableFunc(out.People, func(a, b peopleSearchHit) int {
		switch {
		case strings.EqualFold(a.Handle, b.Handle):
			return 0
		case strings.EqualFold(a.Handle, query):
			return -1
		case strings.EqualFold(b.Handle, query):
			return 1
		default:
			return 0
		}
	})
	if len(out.People) > 50 {
		out.Truncated = true
		out.People = out.People[:50]
	}
	handles := make([]string, 0, len(out.People))
	for _, person := range out.People {
		handles = append(handles, factory.NormalizeHandle(person.Handle))
	}
	var work api.WorkHome
	if err := read(searchRefRelatedPath(p.Workstream, handles, ""), "/v1/work", p.TaskCrewDoer, &work); err != nil {
		return nil, err
	}
	out.Truncated = out.Truncated || work.Truncated
	remaining := (1 << 20) - 4096
	people := out.People
	out.People = out.People[:0]
	for _, person := range people {
		person.Related = peopleRelatedWork(work, p.Workstream, factory.NormalizeHandle(person.Handle), viewer)
		if !work.Truncated {
			count := 0
			for _, hit := range person.Related {
				if hit.Kind == "ask" {
					count++
				}
			}
			person.openAsks = &count
		}
		if len(person.Related) > 32 {
			person.Related = person.Related[:32]
			out.Truncated = true
		}
		raw, err := json.Marshal(person)
		if err != nil {
			return nil, err
		}
		if len(out.People) == 50 || len(raw)+1 > remaining {
			out.Truncated = true
			break
		}
		out.People = append(out.People, person)
		remaining -= len(raw) + 1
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
