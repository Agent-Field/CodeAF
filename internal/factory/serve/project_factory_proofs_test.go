package serve

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectProofRoutingRequiresRecipientAndSourceAccess(t *testing.T) {
	o, path := taskOrg(t, "view")
	github := (&fakeGitHub{t: t}).client()
	o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/repos/acme/private" {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{}`)), Header: http.Header{}}, nil
		}
		return github.Do(r)
	})}
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	o.do(t, "santosh", "PUT", path+"/factory-policy", ws.Rev, map[string]any{"proof_recipients": []string{"mia"}}, 422, nil)
	var policy api.ProjectFactoryPolicy
	o.do(t, "santosh", "PUT", path+"/factory-policy", ws.Rev, map[string]any{"proof_recipients": []string{"abir"}}, 200, &policy)
	remove := map[string]any{"proof_recipients": []string{}}
	o.do(t, "santosh", "PUT", path+"/factory-policy", ws.Rev, remove, 412, nil)

	for repo, words := range map[string]string{"acme/api": "Allowed proof", "acme/private": "Private proof"} {
		if _, err := o.st.Create(factory.Item{Title: words, Repo: repo, PolicyGroup: ws.ID, State: factory.StateLanded,
			Proof: []factory.Claim{{Text: words, OK: true, Evidence: "test log"}}}); err != nil {
			t.Fatal(err)
		}
	}
	o.do(t, "mia", "GET", path+"/factory-proofs", -1, nil, 404, nil)
	o.do(t, "santosh", "GET", path+"/factory-proofs", -1, nil, 403, nil)
	var got api.ProjectFactoryProofs
	o.do(t, "abir", "GET", path+"/factory-proofs", -1, nil, 200, &got)
	if len(got.Proofs) != 1 || len(got.Proofs[0].Claims) != 1 || got.Proofs[0].Claims[0].Text != "Allowed proof" {
		t.Fatalf("proofs crossed source permission: %+v", got.Proofs)
	}
	o.do(t, "santosh", "PUT", path+"/factory-policy", policy.Rev, remove, 200, nil)
	o.do(t, "abir", "GET", path+"/factory-proofs", -1, nil, 403, nil)
}
