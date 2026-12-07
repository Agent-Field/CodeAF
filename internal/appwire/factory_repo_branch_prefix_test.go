package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

type repoBranchPrefixEngine struct {
	factoryEngine
	request OrgRequest
	calls   int
}

func (e *repoBranchPrefixEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.request = req
	e.calls++
	return json.Unmarshal([]byte(`{"repo":"acme/web","prefix":"fx/"}`), out)
}

// factory.repo_branch_prefix_set carries ONE repository's prefix to the
// factory's operator route, checked first: a prefix a worker could not find
// again, a missing prefix or a bad repository is never sent.
func TestRepoBranchPrefixSetSendsOnlyACheckedPrefix(t *testing.T) {
	e := &repoBranchPrefixEngine{}
	out, err := methods["factory.repo_branch_prefix_set"].call(e, json.RawMessage(`{"factory":"f1","repo":"acme/web","prefix":"FX"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(e.request.Body)
	if e.request.Method != http.MethodPut || e.request.Path != "/v1/repos/acme/web/branch-prefix" || string(body) != `{"prefix":"fx/"}` {
		t.Fatalf("request %+v body %s", e.request, body)
	}
	if wire, _ := json.Marshal(out); string(wire) != `{"repo":"acme/web","prefix":"fx/"}` {
		t.Fatalf("answer %s", wire)
	}
	for _, bad := range []string{
		`{"factory":"f1","repo":"acme/web","prefix":"a/b"}`,
		`{"factory":"f1","repo":"acme/web"}`,
		`{"factory":"f1","repo":"acme","prefix":"fx"}`,
		`{"factory":"f1","repo":"../web","prefix":"fx"}`,
	} {
		if _, err := methods["factory.repo_branch_prefix_set"].call(e, json.RawMessage(bad)); err == nil {
			t.Fatalf("%s was sent", bad)
		}
	}
	if e.calls != 1 {
		t.Fatalf("sent %d times, want only the good one", e.calls)
	}
	if !slices.Contains(withFactoryRepoBranchPrefixFeature(Hello{}, e).Features, FeatureFactoryRepoBranchPrefix) {
		t.Fatal("hello does not announce factory.repo_branch_prefix")
	}
}
