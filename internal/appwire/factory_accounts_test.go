package appwire

import (
	"context"
	"encoding/json"
	"testing"
)

type accountsEngine struct {
	orgTaskActionEngine
	checked string
}

func (e *accountsEngine) PublishingAccount(_ context.Context, id string) (PublishingAccount, error) {
	e.checked = id
	return PublishingAccount{State: "missing"}, nil
}

func TestAccountMethodsRequireExplicitChanges(t *testing.T) {
	e := &accountsEngine{}
	read := methods["factory.publishing_account"]
	if _, err := read.call(e, []byte(`{"connection":"northwind"}`)); err != nil || e.checked != "northwind" || e.request.Method != "" {
		t.Fatal("local read should not change an organization", err, e.checked, e.request.Method)
	}
	write := methods["factory.github_reader"]
	for _, ask := range []string{`{"connection":"northwind"}`, `{"connection":"northwind","enabled":null}`, `{"enabled":true}`} {
		if _, err := write.call(e, []byte(ask)); err == nil || e.request.Method != "" {
			t.Fatal("accepted an incomplete request", ask)
		}
	}
	if _, err := write.call(e, []byte(`{"connection":"northwind","enabled":false}`)); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(e.request.Body)
	if e.request.Method != "PUT" || e.request.Path != "/v1/github/reader" || string(b) != `{"enabled":false}` {
		t.Fatalf("unexpected reader request: %+v", e.request)
	}
}
