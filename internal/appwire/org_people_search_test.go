package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type peopleSearchEngine struct{ askSummaryEngine }

func (e *peopleSearchEngine) FactoryOrgCall(ctx context.Context, connection string, req OrgRequest, out any) error {
	if req.Path == "/v1/people?query=pri" {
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
