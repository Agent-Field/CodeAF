package appwire

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type orgMemberVerbsEngine struct{ factoryEngine }

func (*orgMemberVerbsEngine) FactoryOrgCall(_ context.Context, _ string, _ OrgRequest, out any) error {
	return json.Unmarshal([]byte(`{"id":"ws_1","name":"Launch","my_role":"edit","my_verbs":["view","comment","edit"],
		"people":[{"kind":"person","id":"reviewer","name":"A reviewer","role":"comment","verbs":["view","comment","answer"],"role_name":"Reviewer","granted":true}]}`), out)
}

// What a member's role allows here reaches the app: a client offers "Ask
// someone" only to whoever may answer, under an organization's own role too.
func TestOrgWorkstreamReadKeepsEachMembersVerbs(t *testing.T) {
	reply, err := methods["factory.org_workstream"].call(&orgMemberVerbsEngine{}, json.RawMessage(`{"connection":"c1","id":"ws_1"}`))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"my_verbs":["view","comment","edit"]`, `"verbs":["view","comment","answer"]`, `"role_name":"Reviewer"`, `"granted":true`} {
		if !strings.Contains(string(wire), want) {
			t.Fatalf("workstream reply lost %s: %s", want, wire)
		}
	}
}
