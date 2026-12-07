package appwire

import (
	"context"
	"encoding/json"
	"testing"
)

type organizeEngine struct {
	sendEngine
	asked OrganizeAsk
}

func (e *organizeEngine) CrewsOrganize(_ context.Context, p OrganizeAsk) (*OrganizeReply, error) {
	e.asked = p
	return &OrganizeReply{New: []OrganizeNew{}, Additions: []OrganizeAddition{}}, nil
}
func TestCrewsOrganizeDispatchAndFeature(t *testing.T) {
	call := methods[FeatureCrewsOrganize]
	if _, err := call.call(&sendEngine{}, json.RawMessage(`{"pass":"folders"}`)); codeOf(err) != CodeUnknownMethod {
		t.Fatal(err)
	}
	if h := withCrewsOrganizeFeature(Hello{}, &sendEngine{}); len(h.Features) != 0 {
		t.Fatal(h)
	}
	e := &organizeEngine{}
	if h := withCrewsOrganizeFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureCrewsOrganize {
		t.Fatal(h)
	}
	for _, pass := range []string{"folders", "model"} {
		if _, err := call.call(e, json.RawMessage(`{"pass":"`+pass+`"}`)); err != nil || e.asked.Pass != pass {
			t.Fatalf("%s: %v", pass, err)
		}
	}
	for _, p := range []string{`{}`, `{"pass":"all"}`, `{"pass":1}`} {
		if _, err := call.call(e, json.RawMessage(p)); codeOf(err) != CodeBadParams {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestOrganizeProjectLinksUseTheOrganizationConnection(t *testing.T) {
	e := &suggestTeamEngine{}
	preview := json.RawMessage(`{"pass":"project_links","connection":"c1","scope":{"source":"ws_space","chat":"ch_1","project":"ws_p"}}`)
	if _, err := methods[FeatureCrewsOrganize].call(e, preview); err != nil {
		t.Fatal(err)
	}
	apply := json.RawMessage(`{"connection":"c1","approval":"reviewed","revision":3,"confirmed":true}`)
	if _, err := methods[FeatureCrewsOrganizeApply].call(e, apply); err != nil {
		t.Fatal(err)
	}
	if len(e.routes) != 2 || e.routes[0] != "POST /v1/organize/preview" || e.routes[1] != "POST /v1/organize/apply" {
		t.Fatalf("organization routes: %v", e.routes)
	}
	if _, err := methods[FeatureCrewsOrganizeApply].call(e, json.RawMessage(`{"connection":"c1","approval":"reviewed","confirmed":true}`)); codeOf(err) != CodeBadParams {
		t.Fatalf("unguarded apply: %v", err)
	}
}
