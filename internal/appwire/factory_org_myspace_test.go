package appwire

import (
	"context"
	"encoding/json"
	"testing"
)

type orgSpaceEngine struct{ factoryEngine }

func (*orgSpaceEngine) FactoryOrgCall(_ context.Context, _ string, _ OrgRequest, out any) error {
	return json.Unmarshal([]byte(`{"id":"ws_space","name":"My space","space":true}`), out)
}

func TestOrgWorkstreamReadPreservesMySpace(t *testing.T) {
	reply, err := methods["factory.org_workstream"].call(&orgSpaceEngine{}, json.RawMessage(`{"connection":"c1","id":"ws_space"}`))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Space bool `json:"space"`
	}
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Space {
		t.Fatalf("workstream reply lost the server's My space flag: %s", wire)
	}
}
