package appwire

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// serialSearchOrgWork is the previous read order and reply assembly, kept
// here to compare the complete search reply and the original requests.
func serialSearchOrgWork(e Engine, p searchAllParams, query string) (out *GroupsResult2, err error) {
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
	if err := searchRefRead(ctx, o, conn, searchRefWorkPath(p.Workstream, query), p.TaskCrewDoer, &work); err != nil {
		return nil, err
	}
	people, err := searchOrgPeopleScoped(ctx, o, conn, peopleSearchParams{OrgConn: connection, Query: query, Workstream: p.Workstream}, "", false)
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
	return buildSearchReply(groups, query, people.Truncated || work.Truncated)
}

type searchReadStep int

const (
	searchWorkStep searchReadStep = iota
	searchPeopleStep
	searchLibraryStep
	searchStepCount
)

type searchReadTrace struct {
	path              string
	started, finished time.Time
}

type parallelSearchFixture struct {
	factoryEngine
	Tidier
	scope             context.Context
	peopleMatch       bool
	scopeErr          error
	stepErr           [searchStepCount]error
	gate              [searchStepCount]chan struct{}
	started, finished chan searchReadStep

	mu         sync.Mutex
	reads      []*searchReadTrace
	checkedAt  time.Time
	checkCount int
}

type parallelSearchScopeKey struct{}

func (e *parallelSearchFixture) FactoryOrgReadScope(ctx context.Context, connection string) (context.Context, func() error, error) {
	if connection != "c1" {
		return nil, nil, fmt.Errorf("unexpected search scope: %q", connection)
	}
	e.scope = context.WithValue(ctx, parallelSearchScopeKey{}, "fixture caller")
	return e.scope, func() error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.checkedAt = time.Now()
		e.checkCount++
		return e.scopeErr
	}, nil
}

const (
	parallelWorkPath    = "/v1/searchref/work?query=pri&workstream=launch"
	parallelPeoplePath  = "/v1/searchref/people?query=pri"
	parallelLibraryPath = "/v1/searchref/library/search?limit=1&query=pri&workstream=launch"
	parallelRelatedPath = "/v1/searchref/work?person=pri&person=priya&workstream=launch"
	parallelMePath      = "/v1/searchref/me"
)

func (e *parallelSearchFixture) FactoryOrgCall(ctx context.Context, connection string, req OrgRequest, out any) error {
	trace := &searchReadTrace{path: req.Path, started: time.Now()}
	e.mu.Lock()
	e.reads = append(e.reads, trace)
	e.mu.Unlock()
	step := searchStepCount
	defer func() {
		e.mu.Lock()
		trace.finished = time.Now()
		e.mu.Unlock()
		if e.finished != nil && step < searchStepCount {
			e.finished <- step
		}
	}()

	if ctx != e.scope || connection != "c1" || req.Method != http.MethodGet || req.MaxAnswer != 1<<20 || req.Body != nil ||
		req.TaskCrewDoer != (req.Path == parallelWorkPath || req.Path == parallelRelatedPath) {
		return fmt.Errorf("unexpected search request: %s: %+v", connection, req)
	}
	var reply string
	switch req.Path {
	case parallelWorkPath:
		step, reply = searchWorkStep, `{"tasks":[{"id":"t1","ws":"launch","title":"Priority backlog","state":"doing"},
			{"id":"t2","ws":"launch","title":"Pri","state":"needs"},{"id":"t3","ws":"hidden","title":"Pri"}],
			"workstreams":[{"id":"launch","name":"Priority launch"},{"id":"hidden","name":"Priority notes"}]}`
	case parallelPeoplePath:
		step, reply = searchPeopleStep, `{"people":[{"handle":"alex","name":"Alex"}]}`
		if e.peopleMatch {
			reply = `{"people":[{"handle":"priya","name":"Pri"},{"handle":"pri","name":"Pri"}],"truncated":true}`
		}
	case parallelLibraryPath:
		step, reply = searchLibraryStep, `{"pages":[{"id":"p1","title":"Priority brief","from_workstream":"launch","updated_at":"2026-09-01T00:00:00Z"}]}`
	case parallelMePath:
		reply = `{"handle":"viewer"}`
	case parallelRelatedPath:
		reply = `{"tasks":[{"id":"t2","ws":"launch","title":"Pri","state":"needs","owner":{"kind":"person","id":"viewer"},"ask":{"id":"a1","title":"A question","by":{"kind":"person","id":"pri"}}}]}`
	default:
		return fmt.Errorf("unexpected search path: %s", req.Path)
	}
	if step < searchStepCount {
		if gate := e.gate[step]; gate != nil {
			e.started <- step
			select {
			case <-gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := e.stepErr[step]; err != nil {
			return err
		}
	}
	return json.Unmarshal([]byte(reply), out)
}

func runParallelSearchFixture(e *parallelSearchFixture, library bool) (any, error) {
	params := fmt.Sprintf(`{"connection":"c1","query":"pri","workstream":"launch","limit_per_group":1,"task_crew_doer":true,"include_library":%t}`, library)
	return Call(e, "search.all", json.RawMessage(params))
}

func TestOrganizationSearchReplyAndRequestsMatchSerial(t *testing.T) {
	for _, match := range []bool{false, true} {
		for _, library := range []bool{false, true} {
			t.Run(fmt.Sprintf("match=%t/library=%t", match, library), func(t *testing.T) {
				serial := &parallelSearchFixture{peopleMatch: match}
				p := searchAllParams{Connection: "c1", TaskCrewDoer: true, Workstream: "launch", Query: "pri", PerGroup: 1, IncludeLibrary: library}
				want, err := serialSearchOrgWork(serial, p, p.Query)
				if err != nil {
					t.Fatal(err)
				}
				concurrent := &parallelSearchFixture{peopleMatch: match}
				got, err := runParallelSearchFixture(concurrent, library)
				if err != nil {
					t.Fatal(err)
				}
				gotJSON, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				wantJSON, err := json.Marshal(want)
				if err != nil || !bytes.Equal(gotJSON, wantJSON) {
					t.Fatalf("reply = %s, want %s (%v)", gotJSON, wantJSON, err)
				}
				paths := func(e *parallelSearchFixture) []string {
					var paths []string
					var peopleDone, meDone time.Time
					for _, read := range e.reads {
						paths = append(paths, read.path)
						switch read.path {
						case parallelPeoplePath:
							peopleDone = read.finished
						case parallelMePath:
							if peopleDone.IsZero() || read.started.Before(peopleDone) {
								t.Fatal("caller lookup began before the directory completed")
							}
							meDone = read.finished
						case parallelRelatedPath:
							if meDone.IsZero() || read.started.Before(meDone) {
								t.Fatal("related work began before the caller lookup completed")
							}
						}
					}
					slices.Sort(paths)
					return paths
				}
				expected := []string{parallelWorkPath, parallelPeoplePath}
				if match {
					expected = append(expected, parallelMePath, parallelRelatedPath)
				}
				if library {
					expected = append(expected, parallelLibraryPath)
				}
				slices.Sort(expected)
				if got, want := paths(concurrent), paths(serial); !slices.Equal(got, want) || !slices.Equal(got, expected) {
					t.Fatalf("request paths = %v, serial %v, want %v", got, want, expected)
				}
			})
		}
	}
}

func TestOrganizationSearchOverlapsReadsAndKeepsTheirErrorPrecedence(t *testing.T) {
	orders := [][searchStepCount]searchReadStep{
		{searchWorkStep, searchPeopleStep, searchLibraryStep}, {searchWorkStep, searchLibraryStep, searchPeopleStep},
		{searchPeopleStep, searchWorkStep, searchLibraryStep}, {searchPeopleStep, searchLibraryStep, searchWorkStep},
		{searchLibraryStep, searchWorkStep, searchPeopleStep}, {searchLibraryStep, searchPeopleStep, searchWorkStep},
	}
	for mask := range 1 << searchStepCount {
		for _, order := range orders {
			t.Run(fmt.Sprintf("errors=%03b/order=%v", mask, order), func(t *testing.T) {
				e := &parallelSearchFixture{}
				var want error
				for step := range searchStepCount {
					if mask&(1<<step) != 0 {
						e.stepErr[step] = Errorf(CodeForbidden, "read %d refused", step)
						want = cmp.Or(want, e.stepErr[step])
					}
				}
				got, err := finishParallelSearchInOrder(t, e, order, nil)
				if err != want || (got == nil) != (want != nil) {
					t.Fatalf("search returned %v, %v, want error %v", got, err, want)
				}
				assertParallelSearchCheckOrder(t, e, want == nil)
			})
		}
	}
}

func TestOrganizationSearchChecksTheCredentialAfterEveryRead(t *testing.T) {
	e := &parallelSearchFixture{}
	want := Errorf(CodeConflict, "the sign-in changed while this was loading; try again")
	got, err := finishParallelSearchInOrder(t, e, [searchStepCount]searchReadStep{searchLibraryStep, searchPeopleStep, searchWorkStep}, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.scopeErr = want
	})
	if got != nil || err != want {
		t.Fatalf("a stale search returned %v, %v", got, err)
	}
	assertParallelSearchCheckOrder(t, e, true)
}

func finishParallelSearchInOrder(t *testing.T, e *parallelSearchFixture, order [searchStepCount]searchReadStep, whileBlocked func()) (any, error) {
	t.Helper()
	e.started = make(chan searchReadStep, searchStepCount)
	e.finished = make(chan searchReadStep, searchStepCount)
	for i := range e.gate {
		e.gate[i] = make(chan struct{})
	}
	type result struct {
		out        any
		err        error
		returnedAt time.Time
	}
	done := make(chan result, 1)
	go func() {
		out, err := runParallelSearchFixture(e, true)
		done <- result{out, err, time.Now()}
	}()
	released := [searchStepCount]bool{}
	defer func() {
		for i, gate := range e.gate {
			if !released[i] {
				close(gate)
			}
		}
	}()
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	started := [searchStepCount]bool{}
	for range searchStepCount {
		select {
		case step := <-e.started:
			if started[step] {
				t.Fatalf("read %d started twice", step)
			}
			started[step] = true
		case <-timeout.C:
			t.Fatalf("reads did not overlap: started %v before any was released", started)
		}
	}
	if whileBlocked != nil {
		whileBlocked()
	}
	for _, step := range order {
		close(e.gate[step])
		released[step] = true
		select {
		case actual := <-e.finished:
			if actual != step {
				t.Fatalf("read %d ended before released read %d", actual, step)
			}
		case <-timeout.C:
			t.Fatalf("released read %d did not complete", step)
		}
	}
	select {
	case got := <-done:
		for _, read := range e.reads {
			if read.finished.After(got.returnedAt) {
				t.Fatalf("search returned before %s finished", read.path)
			}
		}
		return got.out, got.err
	case <-timeout.C:
		t.Fatal("search did not return after every read finished")
		return nil, nil
	}
}

func assertParallelSearchCheckOrder(t *testing.T, e *parallelSearchFixture, wantChecked bool) {
	t.Helper()
	wantChecks := 0
	if wantChecked {
		wantChecks = 1
	}
	if len(e.reads) != int(searchStepCount) || e.checkCount != wantChecks {
		t.Fatalf("search made %d reads and %d final checks", len(e.reads), e.checkCount)
	}
	for _, read := range e.reads {
		if read.finished.IsZero() || wantChecked && e.checkedAt.Before(read.finished) {
			t.Fatalf("final check at %s before %s completed at %s", e.checkedAt, read.path, read.finished)
		}
	}
}
