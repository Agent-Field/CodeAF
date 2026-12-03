package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

type teamLeadEngine struct {
	factoryEngine
	connection string
	requests   []OrgRequest
}

func (e *teamLeadEngine) FactoryOrgCall(_ context.Context, connection string, req OrgRequest, out any) error {
	e.connection = connection
	e.requests = append(e.requests, req)
	raw, err := json.Marshal(req.Body)
	if err != nil {
		return err
	}
	var body struct {
		Lead string `json:"lead"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	if body.Lead == "raj" {
		return Errorf(CodeBadParams, "a team's lead is one of its members; add them to the team first")
	}
	raw, _ = json.Marshal(map[string]string{"id": "tm_one", "name": "Platform", "lead": body.Lead})
	return json.Unmarshal(raw, out)
}

func TestTeamLeadMethodsKeepTheSameRequestsAndReplies(t *testing.T) {
	for _, tc := range []struct {
		name, params, body, result, refusal string
	}{
		{"blank", `{"connection":"c","team":"tm_one","lead":"  "}`, `{"lead":""}`, `{"id":"tm_one","name":"Platform","members":[]}`, ""},
		{"valid", `{"connection":"c","team":"tm_one","lead":" @Priya "}`, `{"lead":"Priya"}`, `{"id":"tm_one","name":"Platform","members":[],"lead":"Priya"}`, ""},
		{"invalid lead", `{"connection":"c","team":"tm_one","lead":"a/b"}`, "", "", "handle must be a GitHub handle"},
		{"invalid team", `{"connection":"c","team":"bad/team","lead":"a/b"}`, "", "", "team is not an id this organization gave"},
		{"nonmember", `{"connection":"c","team":"tm_one","lead":"raj"}`, `{"lead":"raj"}`, "", "a team's lead is one of its members; add them to the team first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &teamLeadEngine{}
			for _, name := range []string{"factory.team_set_lead", "factory.team_lead_set"} {
				e.requests = nil
				out, err := methods[name].call(e, json.RawMessage(tc.params))
				if tc.refusal != "" {
					if codeOf(err) != CodeBadParams || err.Error() != CodeBadParams+": "+tc.refusal {
						t.Fatalf("%s refusal = %v, want %q", name, err, tc.refusal)
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					if raw, err := json.Marshal(out); err != nil || string(raw) != tc.result {
						t.Fatalf("%s reply = %s, %v", name, raw, err)
					}
				}
				if tc.body == "" {
					if len(e.requests) != 0 {
						t.Fatalf("%s sent a refused request: %+v", name, e.requests)
					}
					continue
				}
				if len(e.requests) != 1 {
					t.Fatalf("%s sent %d requests", name, len(e.requests))
				}
				req := e.requests[0]
				if body, err := json.Marshal(req.Body); err != nil || string(body) != tc.body ||
					e.connection != "c" || req.Method != http.MethodPut || req.Path != "/v1/teams/tm_one/lead" {
					t.Fatalf("%s sent %+v with body %s, %v", name, req, body, err)
				}
			}
		})
	}
	for _, name := range []string{"factory.team_set_lead", "factory.team_lead_set"} {
		_, err := methods[name].call(&fakeEngine{}, json.RawMessage(`{"connection":"c","team":"tm_one"}`))
		if codeOf(err) != CodeUnknownMethod || err.Error() != CodeUnknownMethod+": this engine does not serve "+name {
			t.Fatalf("%s attribution = %v", name, err)
		}
	}
}
