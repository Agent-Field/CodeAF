package appwire

import (
	"cmp"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgSearch advertises connection-scoped universal search.
const FeatureOrgSearch = "search.org"

type searchAllParams struct {
	Connection     string `json:"connection,omitempty"`
	TaskCrewDoer   bool   `json:"task_crew_doer,omitempty"`
	Workstream     string `json:"workstream,omitempty"`
	Query          string `json:"query"`
	PerGroup       int    `json:"limit_per_group"`
	IncludeLibrary bool   `json:"include_library,omitempty"`
}

func searchAll(e Engine, p searchAllParams) (*GroupsResult2, error) {
	t, err := tidier(e, "search.all")
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(p.Query)
	if query == "" {
		return nil, Errorf(CodeBadParams, "search.all needs a query")
	}
	if p.PerGroup <= 0 || p.PerGroup > 50 {
		p.PerGroup = 8
	}
	var groups []HitGroup
	var truncated bool
	if p.Connection == "" {
		if p.IncludeLibrary {
			return nil, Errorf(CodeBadParams, "include_library needs an organization connection")
		}
		groups, err = t.SearchAll(query, p.PerGroup)
		if err != nil {
			return nil, err
		}
	} else {
		result, err := searchOrgWork(e, p, query)
		if err != nil {
			return nil, err
		}
		groups, truncated = result.Groups, result.Truncated
	}
	if p.Connection == "" {
		annotateSearchMatches(groups, query)
	}
	for i := range groups {
		groups[i].Hits = nonNil(groups[i].Hits)
	}
	return &GroupsResult2{Groups: nonNil(groups), Truncated: truncated}, nil
}

func searchOrgWork(e Engine, p searchAllParams, query string) (out *GroupsResult2, err error) {
	o, err := factoryOrgOf(e, "search.all")
	if err != nil {
		return nil, err
	}
	connection := OrgConn{Connection: p.Connection, TaskCrewDoer: p.TaskCrewDoer}
	conn, err := connection.id()
	if err != nil {
		return nil, err
	}
	if p.Workstream != "" {
		p.Workstream, err = orgSegment("workstream", p.Workstream)
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := factoryCall()
	defer cancel()
	ctx, check, err := orgSearchScope(ctx, o, conn)
	if err != nil {
		return nil, err
	}
	defer checkOrgSearchReply(&out, &err, check)
	var work api.WorkHome
	if err := searchRefRead(ctx, o, conn, searchRefWorkPath(p.Workstream), p.TaskCrewDoer, &work); err != nil {
		return nil, err
	}
	people, err := searchOrgPeopleUsingWork(ctx, o, conn, peopleSearchParams{OrgConn: connection, Query: query, Workstream: p.Workstream}, &work)
	if err != nil {
		return nil, err
	}
	personHits := HitGroup{Kind: HitPerson}
	for _, person := range people.People {
		title := person.Name
		if title == "" {
			title = person.Handle
		}
		personHits.Hits = append(personHits.Hits, Hit{Kind: HitPerson, ID: person.Handle, Title: title, OpenAsks: person.openAsks})
	}
	needle := strings.ToLower(strings.TrimPrefix(query, "@"))
	sortPersonHits := func(a, b Hit) int {
		return cmp.Or(cmp.Compare(searchRelevance(&a, needle), searchRelevance(&b, needle)), cmp.Compare(a.ID, b.ID))
	}
	slices.SortStableFunc(personHits.Hits, sortPersonHits)
	taskHits := HitGroup{Kind: HitTask}
	workstreamHits := HitGroup{Kind: HitWorkstream}
	workNeedle := strings.ToLower(query)
	for _, task := range work.Tasks {
		if p.Workstream != "" && p.Workstream != task.WS {
			continue
		}
		if strings.Contains(strings.ToLower(task.Title), workNeedle) {
			taskHits.Hits = append(taskHits.Hits, Hit{Kind: HitTask, ID: task.ID, Title: task.Title, State: task.State, Workstream: task.WS})
		}
	}
	for _, ws := range work.Workstreams {
		if p.Workstream != "" && p.Workstream != ws.ID {
			continue
		}
		if strings.Contains(strings.ToLower(ws.Name), workNeedle) {
			workstreamHits.Hits = append(workstreamHits.Hits, Hit{Kind: HitWorkstream, ID: ws.ID, Title: ws.Name, State: ws.Stage})
		}
	}
	groups := []HitGroup{taskHits, personHits, workstreamHits}
	if p.IncludeLibrary {
		params := url.Values{"query": {query}, "limit": {strconv.Itoa(p.PerGroup)}}
		if p.Workstream != "" {
			params.Set("workstream", p.Workstream)
		}
		var pages api.OrgLibrarySearch
		if err := searchRefRead(ctx, o, conn, "/v1/library/search?"+params.Encode(), false, &pages); err != nil {
			return nil, err
		}
		pageHits := HitGroup{Kind: HitLibraryPage}
		for _, page := range pages.Pages {
			hit := Hit{Kind: HitLibraryPage, ID: page.ID, Title: page.Title, Workstream: page.FromWorkstream, Matches: page.Matches}
			if !page.UpdatedAt.IsZero() {
				hit.At = &page.UpdatedAt
			}
			pageHits.Hits = append(pageHits.Hits, hit)
		}
		groups = append(groups, pageHits)
	}
	for i := range groups {
		group := &groups[i]
		slices.SortStableFunc(group.Hits, func(a, b Hit) int {
			return cmp.Compare(searchRelevance(&a, needle), searchRelevance(&b, needle))
		})
		group.Hits = group.Hits[:min(p.PerGroup, len(group.Hits))]
	}
	rankSearchHits(groups, needle)
	annotateSearchMatches(groups, query)
	return &GroupsResult2{Groups: groups, Truncated: people.Truncated || work.Truncated}, nil
}

func rankSearchHits(groups []HitGroup, needle string) {
	var hits []*Hit
	for _, group := range groups {
		for i := range group.Hits {
			hits = append(hits, &group.Hits[i])
		}
	}
	slices.SortStableFunc(hits, func(a, b *Hit) int {
		return cmp.Or(cmp.Compare(searchRelevance(a, needle), searchRelevance(b, needle)), cmp.Compare(personPriority(a), personPriority(b)))
	})
	for i, hit := range hits {
		hit.Rank = i + 1
	}
}

func personPriority(hit *Hit) int {
	if hit.Kind == HitPerson {
		return 0
	}
	return 1
}

func searchRelevance(hit *Hit, needle string) int {
	score := nameRelevance(hit.Title, needle)
	if hit.Kind == HitPerson {
		score = min(score, nameRelevance(hit.ID, needle))
	}
	return score
}

func nameRelevance(name, needle string) int {
	name = strings.ToLower(name)
	switch {
	case name == needle:
		return 0
	case strings.HasPrefix(name, needle):
		return 1
	case strings.Contains(name, needle):
		return 2
	default:
		return 3
	}
}
