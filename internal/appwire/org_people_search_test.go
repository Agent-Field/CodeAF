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
