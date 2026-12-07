package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// The complete appwire -> app backend -> real factory handler -> simulated
// GitHub path: hello announces the method, and the answer is the pipeline
// file's newest commit, read with the caller's credential.
func TestFactoryPipelineLastChangeSaysWhoLastChangedThePipelineFile(t *testing.T) {
	const token = "simulated-profile-credential"
	sha := strings.Repeat("4", 40)
	client := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/repos/acme/api/commits" || r.URL.Query().Get("path") != factory.PipelineFile ||
			r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("GitHub request escaped its read: %s %s", r.Method, r.URL)
		}
		body := `[{"sha":"` + sha + `","commit":{"author":{"name":"Mona Lisa","date":"2026-11-30T10:00:00Z"}},"author":{"login":"mona"}}]`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	h := serve.New(factory.Seam{}, serve.Config{Mode: api.FactorySolo, AccessToken: testHostToken, OperatorLogin: "alice",
		GitHubToken: func(context.Context) string { return token }, GitHubHTTPClient: client})
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); h.Close() })
	w := newFactoryWire(t, testFactoryHub(t))
	var conn appwire.FactoryConnection
	w.must("factory.attach", map[string]any{"url": srv.URL, "token": testHostToken}, &conn)
	if !strings.Contains(w.hello, `"`+appwire.FeatureFactoryPipelineLastChange+`"`) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryPipelineLastChange, w.hello)
	}
	var out appwire.FactoryPipelineLastChange
	w.must("factory.pipeline_last_change", map[string]any{"factory": conn.ID, "repo": "acme/api"}, &out)
	if out.State != "file" || out.SHA != sha || out.By != "mona" || out.ByName != "Mona Lisa" || out.At == nil ||
		out.At.Format("2006-01-02T15:04:05Z07:00") != "2026-11-30T10:00:00Z" || out.Repo != "acme/api" || out.Path != factory.PipelineFile {
		t.Fatalf("%+v", out)
	}
	w.neverSaid(token)
}
