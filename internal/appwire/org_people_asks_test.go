package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type askSummaryEngine struct {
	factoryEngine
}

func (*askSummaryEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	if req.Method != http.MethodGet {
		return Errorf(CodeBadParams, "expected a read")
	}
	switch req.Path {
	case "/v1/searchref/me":
		return json.Unmarshal([]byte(`{"handle":"viewer"}`), out.(*api.Me))
	case "/v1/searchref/work", "/v1/searchref/work?query=pri&workstream=launch", "/v1/searchref/work?asked_by=priya&workstream=launch", "/v1/searchref/work?person=priya&workstream=launch":
		return json.Unmarshal([]byte(`{"tasks":[
			{"id":"t1","ws":"launch","state":"needs","owner":{"kind":"person","id":"viewer"},
			 "ask":{"id":"a1","title":"Retry cap?","by":{"kind":"person","id":"priya"},"asked_at":"2026-11-29T12:00:00Z"},
			 "asks":[{"id":"a2","title":"Other decider","decider":{"id":"abir"},"by":{"kind":"person","id":"priya"}},
			         {"id":"a3","title":"Other sender","decider":{"id":"viewer"},"by":{"kind":"person","id":"abir"}},
			         {"id":"a4","title":"Named decider","decider":{"id":"viewer"},"by":{"kind":"person","id":"priya"}}]},
			{"id":"t2","ws":"launch","state":"done","owner":{"kind":"person","id":"viewer"},"ask":{"id":"a5","by":{"kind":"person","id":"priya"}}},
			{"id":"t3","ws":"docs","state":"needs","owner":{"kind":"person","id":"viewer"},"ask":{"id":"a6","by":{"kind":"person","id":"priya"}}}
		]}`), out.(*api.WorkHome))
	default:
		return Errorf(CodeBadParams, "unexpected route")
	}
}

func TestPersonAskSummaryUsesTheAuthenticatedDeciderAndScope(t *testing.T) {
	e := &askSummaryEngine{}
	if !slices.Contains(helloFeatures(t, e), "org.people.ask_summary") {
		t.Fatal("Ask summary feature is missing")
	}
	out, err := methods["org.people.ask_summary"].call(e, []byte(`{"connection":"c1","person":"Priya","workstream":"launch"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	want := `{"asks":[{"id":"a1","title":"Retry cap?","target":{"workstream":"launch","task":"t1"},"asked_at":"2026-11-29T12:00:00Z"},{"id":"a4","title":"Named decider","target":{"workstream":"launch","task":"t1"}}]}`
	if err != nil || string(raw) != want {
		t.Fatalf("Ask summary = %s, %v", raw, err)
	}
}
