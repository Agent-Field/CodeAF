package appwire

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/searchtext"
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
	if p.Connection != "" {
		return searchOrgWork(e, p, query)
	}
	if p.IncludeLibrary {
		return nil, Errorf(CodeBadParams, "include_library needs an organization connection")
	}
	groups, err := t.SearchAll(query, p.PerGroup)
	if err != nil {
		return nil, err
	}
	out, err := buildSearchReply(groups, query, false)
	if err == nil && searchHits(groups) == 0 {
		out.Alternatives = searchAlternatives(query, func(q string) (SearchAlternative, bool) {
			found, err := t.SearchAll(q, p.PerGroup)
			if err != nil {
				return SearchAlternative{}, false
			}
			alt := SearchAlternative{Query: q, Count: searchHits(found)}
			alt.Capped = slices.ContainsFunc(found, func(g HitGroup) bool { return len(g.Hits) >= p.PerGroup })
			return alt, true
		})
	}
	return out, err
}

// FeatureSearchAllAlternatives is announced when a local search.all that
// found nothing offers alternatives: near queries with real result counts.
const FeatureSearchAllAlternatives = "search.all.alternatives"

// SearchAlternative is a near query and the hits a search of it found,
// at most per_group in each group (Capped says a group was full).
type SearchAlternative struct {
	Query  string `json:"query"`
	Count  int    `json:"count"`
	Capped bool   `json:"capped,omitempty"`
}

// searchAlternativesMost and searchAlternativeTries bound what an empty
// search offers and how many extra searches it may run.
const (
	searchAlternativesMost = 2
	searchAlternativeTries = 4
)

func searchHits(groups []HitGroup) int {
	n := 0
	for _, g := range groups {
		n += len(g.Hits)
	}
	return n
}

// nearQueries are the queries an empty search tries, nearest first: the
// query with one word left out (the shortest word first), then, for each
// word of five or more letters, the word without its last two letters.
func nearQueries(query string) []string {
	words := strings.Fields(query)
	var out []string
	add := func(q string) {
		if q = strings.TrimSpace(q); q != "" && !strings.EqualFold(q, query) && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	if len(words) > 1 {
		order := make([]int, len(words))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return utf8.RuneCountInString(words[a]) - utf8.RuneCountInString(words[b]) })
		for _, skip := range order {
			add(strings.Join(slices.Delete(slices.Clone(words), skip, skip+1), " "))
		}
	}
	for i, w := range words {
		if r := []rune(w); len(r) >= 5 {
			trimmed := slices.Clone(words)
			trimmed[i] = string(r[:len(r)-2])
			add(strings.Join(trimmed, " "))
		}
	}
	return out
}

// searchAlternatives runs at most searchAlternativeTries near queries and
// keeps the first searchAlternativesMost that found something.
func searchAlternatives(query string, search func(string) (SearchAlternative, bool)) []SearchAlternative {
	var out []SearchAlternative
	for i, q := range nearQueries(query) {
		if i >= searchAlternativeTries || len(out) >= searchAlternativesMost {
			break
		}
		if alt, ok := search(q); ok && alt.Count > 0 {
			out = append(out, alt)
		}
	}
	return out
}

const searchReplyBudget = (1 << 20) - 4096

func buildSearchReply(groups []HitGroup, query string, truncated bool) (*GroupsResult2, error) {
	annotateSearchMatches(groups, query)
	for i := range groups {
		groups[i].Hits = nonNil(groups[i].Hits)
	}
	out := &GroupsResult2{Groups: nonNil(groups), Truncated: truncated}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(raw) <= searchReplyBudget {
		return out, nil
	}

	// Keep all result identities if removing rich match data makes them fit.
	out.Truncated = true
	for i := range groups {
		for j := range groups[i].Hits {
			groups[i].Hits[j].Matches = nil
		}
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(raw) <= searchReplyBudget {
		return out, nil
	}

	type candidate struct {
		group int
		hit   Hit
	}
	var candidates []candidate
	empty := make([]HitGroup, len(groups))
	for i, group := range groups {
		empty[i] = HitGroup{Kind: group.Kind, Hits: []Hit{}, Searched: group.Searched}
		for _, hit := range group.Hits {
			candidates = append(candidates, candidate{i, hit})
		}
	}
	out.Groups = nonNil(empty)
	raw, err = json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(raw) > searchReplyBudget {
		return &GroupsResult2{Groups: []HitGroup{}, Truncated: true}, nil
	}
	remaining := searchReplyBudget - len(raw)
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		return cmp.Compare(a.hit.Rank, b.hit.Rank)
	})
	for _, row := range candidates {
		raw, err := json.Marshal(row.hit)
		if err != nil {
			return nil, err
		}
		if len(raw)+1 > remaining && row.hit.Excerpt != "" {
			row.hit.Excerpt = ""
			raw, err = json.Marshal(row.hit)
			if err != nil {
				return nil, err
			}
		}
		if len(raw)+1 <= remaining {
			out.Groups[row.group].Hits = append(out.Groups[row.group].Hits, row.hit)
			remaining -= len(raw) + 1
		}
	}
	return out, nil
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
	var people *peopleSearchReply
	var pages api.OrgLibrarySearch
	var workErr, peopleErr, libraryErr error
	var reads sync.WaitGroup
	reads.Go(func() {
		workErr = searchRefRead(ctx, o, conn, searchRefWorkPath(p.Workstream, query), p.TaskCrewDoer, &work)
	})
	reads.Go(func() {
		people, peopleErr = searchOrgPeopleScoped(ctx, o, conn, peopleSearchParams{OrgConn: connection, Query: query, Workstream: p.Workstream}, "", false)
	})
	if p.IncludeLibrary {
		reads.Go(func() {
			params := url.Values{"query": {query}, "limit": {strconv.Itoa(p.PerGroup)}}
			if p.Workstream != "" {
				params.Set("workstream", p.Workstream)
			}
			libraryErr = searchRefRead(ctx, o, conn, "/v1/library/search?"+params.Encode(), false, &pages)
		})
	}
	// Wait for every read before checking the scope or choosing the first
	// refusal in the original order, regardless of which read finished first.
	reads.Wait()
	if err := cmp.Or(workErr, peopleErr, libraryErr); err != nil {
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
	return buildSearchReply(groups, query, people.Truncated || work.Truncated)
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
	score := searchtext.Relevance(hit.Title, needle)
	if hit.Kind == HitPerson {
		handleScore := searchtext.Relevance(hit.ID, needle)
		if handleScore == 0 {
			return -1
		}
		score = min(score, handleScore)
	}
	return score
}
