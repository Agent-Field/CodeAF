package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type peopleSearchEngine struct{ askSummaryEngine }

func (e *peopleSearchEngine) FactoryOrgCall(ctx context.Context, connection string, req OrgRequest, out any) error {
	if req.Path == "/v1/searchref/people?query=pri" {
		return json.Unmarshal([]byte(`{"people":[{"handle":"priya","name":"Priya","status":"active"},{"handle":"abir","name":"Abir","status":"away"}]}`), out.(*api.People))
	}
	return e.askSummaryEngine.FactoryOrgCall(ctx, connection, req, out)
}

func TestPeopleSearchUsesVisibleWorkAndAuthenticatedDecider(t *testing.T) {
	e := &peopleSearchEngine{}
	const method = "org.people.search"
	if !slices.Contains(helloFeatures(t, e), method) {
		t.Fatal("missing people search feature")
	}
	out, err := methods[method].call(e, []byte(`{"connection":"c1","query":"Pri","workstream":"launch"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	want := `{"people":[{"handle":"priya","name":"Priya","presence":"active","time_zone":null,"local_time":null,"related":[{"kind":"ask","id":"a1","title":"Retry cap?","workstream":"launch","task":"t1","relationship":"raised","owner":"viewer","decider":"viewer"},{"kind":"ask","id":"a4","title":"Named decider","workstream":"launch","task":"t1","relationship":"raised","owner":"viewer","decider":"viewer"}]}]}`
	if err != nil || string(raw) != want {
		t.Fatalf("people search = %s, %v", raw, err)
	}
}

type universalPeopleSearchEngine struct {
	peopleSearchEngine
	Tidier
}

func (*universalPeopleSearchEngine) SearchAll(string, int) ([]HitGroup, error) {
	return []HitGroup{{Kind: "task", Hits: []Hit{{Kind: "task", ID: "t1", Title: "Prioritize private notes"}}}}, nil
}

func (e *universalPeopleSearchEngine) FactoryOrgCall(ctx context.Context, connection string, req OrgRequest, out any) error {
	if err := e.peopleSearchEngine.FactoryOrgCall(ctx, connection, req, out); err != nil {
		return err
	}
	if work, ok := out.(*api.WorkHome); ok {
		work.Tasks[0].Title = "Prioritize organization launch"
	}
	return nil
}

func TestSearchAllAddsPeopleOnlyWithAnExplicitOrganization(t *testing.T) {
	e := &universalPeopleSearchEngine{}
	plain, err := Call(e, "search.all", json.RawMessage(`{"query":"pri"}`))
	if err != nil {
		t.Fatal(err)
	}
	if groups := plain.(*GroupsResult2).Groups; len(groups) != 1 || groups[0].Hits[0].Rank != 0 {
		t.Fatalf("unscoped groups = %+v", groups)
	}
	scoped, err := Call(e, "search.all", json.RawMessage(`{"query":"pri","connection":"c1","workstream":"launch"}`))
	if err != nil {
		t.Fatal(err)
	}
	groups := scoped.(*GroupsResult2).Groups
	if len(groups) != 3 || groups[0].Hits[0].Rank != 2 || groups[0].Hits[0].Title != "Prioritize organization launch" || groups[1].Kind != HitPerson || len(groups[1].Hits) != 1 {
		t.Fatalf("organization groups = %+v", groups)
	}
	hit := groups[1].Hits[0]
	if hit.ID != "priya" || hit.Title != "Priya" || hit.OpenAsks == nil || *hit.OpenAsks != 2 || hit.Rank != 1 {
		t.Fatalf("person hit = %+v", hit)
	}
}

type searchCallerKey struct{}
type switchingSearchEngine struct {
	universalPeopleSearchEngine
	reads atomic.Int32
}

func (e *switchingSearchEngine) FactoryOrgReadScope(ctx context.Context, _ string) (context.Context, func() error, error) {
	return context.WithValue(ctx, searchCallerKey{}, true), func() error {
		if e.reads.Load() > 1 {
			return Errorf(CodeConflict, "sign-in switched")
		}
		return nil
	}, nil
}

func (e *switchingSearchEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	e.reads.Add(1)
	return e.universalPeopleSearchEngine.FactoryOrgCall(ctx, conn, req, out)
}

func TestOrganizationSearchRejectsCallerChangeAcrossSubreads(t *testing.T) {
	e := &switchingSearchEngine{}
	got, err := Call(e, "search.all", json.RawMessage(`{"query":"pri","connection":"c1","workstream":"launch"}`))
	if err == nil || got != nil {
		t.Fatalf("mixed caller results escaped: %v, %v", got, err)
	}
}

type crowdedPeopleSearchEngine struct{ peopleSearchEngine }

func (e *crowdedPeopleSearchEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	if work, ok := out.(*api.WorkHome); ok {
		for i := range 350 {
			work.Tasks = append(work.Tasks, factory.WorkstreamTask{ID: strconv.Itoa(i), WS: "launch", Title: strings.Repeat("<", 300), Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "priya"}})
		}
		return nil
	}
	return e.peopleSearchEngine.FactoryOrgCall(ctx, conn, req, out)
}

func TestOrganizationPeopleSearchReportsTruncatedRelatedRows(t *testing.T) {
	got, err := Call(&crowdedPeopleSearchEngine{}, "org.people.search", json.RawMessage(`{"connection":"c1","query":"pri"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(raw), `"truncated":true`) || len(raw) >= 1<<20 {
		t.Fatalf("unbounded people result (%d bytes): %v", len(raw), err)
	}
}

type legacyPeopleEngine struct{ peopleSearchEngine }

func (e *legacyPeopleEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	if strings.HasPrefix(req.Path, "/v1/searchref/") {
		return Errorf(CodeNotFound, "%s", api.EndpointNotFound)
	}
	req.Path = strings.Replace(req.Path, "/v1/", "/v1/searchref/", 1)
	return e.peopleSearchEngine.FactoryOrgCall(ctx, conn, req, out)
}

func TestExistingOrganizationPeopleMethodsWorkWithOldFactoryRoutes(t *testing.T) {
	e := &legacyPeopleEngine{}
	got, err := Call(e, "org.people.search", json.RawMessage(`{"connection":"c1","query":"pri","workstream":"launch"}`))
	if err != nil || len(got.(*peopleSearchReply).People) != 1 {
		t.Fatalf("legacy people search = %v, %v", got, err)
	}
	got, err = Call(e, "org.people.ask_summary", json.RawMessage(`{"connection":"c1","person":"priya","workstream":"launch"}`))
	if err != nil || len(got.(*personAskSummaries).Asks) != 2 {
		t.Fatalf("legacy Ask summary = %v, %v", got, err)
	}
}

type tiedPeopleSearchEngine struct{ universalPeopleSearchEngine }

func (e *tiedPeopleSearchEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	if directory, ok := out.(*api.People); ok {
		return json.Unmarshal([]byte(`{"people":[{"handle":"pri","name":"Pri"},{"handle":"aaa","name":"Pri"}]}`), directory)
	}
	if _, ok := out.(*api.WorkHome); ok {
		return nil
	}
	return e.universalPeopleSearchEngine.FactoryOrgCall(ctx, conn, req, out)
}

func TestSearchAllKeepsExactHandleAtTheSingleResultLimit(t *testing.T) {
	got, err := Call(&tiedPeopleSearchEngine{}, "search.all", json.RawMessage(`{"connection":"c1","query":"pri","limit_per_group":1}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range got.(*GroupsResult2).Groups {
		if group.Kind == HitPerson && len(group.Hits) == 1 && group.Hits[0].ID == "pri" {
			return
		}
	}
	t.Fatalf("exact handle lost at the final sort: %+v", got)
}

type tokenlessSoloPeopleEngine struct{ peopleSearchEngine }

func (*tokenlessSoloPeopleEngine) FactoryOrgSoloDirectory(context.Context, string) (bool, error) {
	return true, nil
}
func (*tokenlessSoloPeopleEngine) FactoryOrgReadScope(context.Context, string) (context.Context, func() error, error) {
	return nil, nil, Errorf(CodeSignedOut, "no signed-in caller")
}

func TestOrganizationPeopleSearchReturnsAnEmptyConfirmedSoloDirectory(t *testing.T) {
	got, err := Call(&tokenlessSoloPeopleEngine{}, "org.people.search", json.RawMessage(`{"connection":"solo","query":"mia"}`))
	if err != nil {
		t.Fatal(err)
	}
	people := got.(*peopleSearchReply).People
	if people == nil || len(people) != 0 {
		t.Fatalf("solo directory = %+v", people)
	}
}

type unreachablePeopleFactory struct {
	tokenlessSoloPeopleEngine
	transportCalls int
}

func (e *unreachablePeopleFactory) FactoryOrgSoloDirectory(context.Context, string) (bool, error) {
	e.transportCalls++
	return false, Errorf(CodeUnreachable, "factory is unreachable")
}

func (e *unreachablePeopleFactory) FactoryOrgCall(context.Context, string, OrgRequest, any) error {
	e.transportCalls++
	return Errorf(CodeUnreachable, "factory is unreachable")
}

func TestOrganizationPeopleSearchValidatesBeforeTransport(t *testing.T) {
	for _, tc := range []struct{ name, params string }{
		{"query", `{"connection":"solo","query":"@"}`},
		{"workstream", `{"connection":"solo","query":"mia","workstream":"bad/path"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &unreachablePeopleFactory{}
			_, err := Call(e, "org.people.search", json.RawMessage(tc.params))
			wireErr, ok := err.(*Error)
			if !ok || wireErr.Code != CodeBadParams || e.transportCalls != 0 {
				t.Fatalf("error = %v, transport calls = %d, want bad_params and zero calls", err, e.transportCalls)
			}
		})
	}
}
