package appwire

import (
	"cmp"
	"slices"
	"strings"
)

type searchAllParams struct {
	Connection string `json:"connection,omitempty"`
	Workstream string `json:"workstream,omitempty"`
	Query      string `json:"query"`
	PerGroup   int    `json:"limit_per_group"`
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
	groups, err := t.SearchAll(query, p.PerGroup)
	if err != nil {
		return nil, err
	}
	if p.Connection != "" {
		people, err := searchOrgPeople(e, peopleSearchParams{
			OrgConn: OrgConn{Connection: p.Connection}, Query: query, Workstream: p.Workstream,
		})
		if err != nil {
			return nil, err
		}
		personHits := HitGroup{Kind: HitPerson}
		for _, person := range people.People {
			open := 0
			for _, related := range person.Related {
				if related.Kind == "ask" {
					open++
				}
			}
			title := person.Name
			if title == "" {
				title = person.Handle
			}
			personHits.Hits = append(personHits.Hits, Hit{Kind: HitPerson, ID: person.Handle, Title: title, OpenAsks: &open})
		}
		needle := strings.ToLower(strings.TrimPrefix(query, "@"))
		slices.SortStableFunc(personHits.Hits, func(a, b Hit) int {
			return cmp.Or(cmp.Compare(searchRelevance(&a, needle), searchRelevance(&b, needle)), cmp.Compare(a.ID, b.ID))
		})
		personHits.Hits = personHits.Hits[:min(p.PerGroup, len(personHits.Hits))]
		groups = append(groups, personHits)
		rankSearchHits(groups, needle)
	}
	annotateSearchMatches(groups, query)
	for i := range groups {
		groups[i].Hits = nonNil(groups[i].Hits)
	}
	return &GroupsResult2{nonNil(groups)}, nil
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
