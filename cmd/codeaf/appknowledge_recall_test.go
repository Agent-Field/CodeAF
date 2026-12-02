package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

func setUpQuotedRecall(t *testing.T, address, key, model string) *appBackend {
	t.Helper()
	profile := appDayProfile(t)
	models := catalog.Load(t.Context(), catalog.Options{BaseURL: address, APIKey: key, Dir: t.TempDir(), NoDedicatedMedia: true})
	t.Cleanup(models.Close)
	b := newFakeBackend(newAppRecorder(), nil)
	t.Cleanup(func() { _ = b.Close() })
	b.profileDir = profile
	if address != config.DefaultBaseURL {
		fixture, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		b.knowledgeRecall.transport = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			clone := r.Clone(r.Context())
			clone.URL.Scheme, clone.URL.Host = fixture.Scheme, fixture.Host
			clone.URL.Path = strings.TrimPrefix(clone.URL.Path, "/api/v1")
			return http.DefaultTransport.RoundTrip(clone)
		})}
	}
	b.roleBuild.load = func() (config.Config, error) {
		return config.Config{ProfileDir: profile, APIKey: key, BaseURL: config.DefaultBaseURL, Model: model, Models: models}, nil
	}
	fixture := `{"relations":[],"sources":{},"claims":[],"notes":[
		{"id":"relay","title":"Relay port","kind":"subject","scope":"codeaf","sections":[{"heading":"Port","paragraphs":[{"text":"The relay listens on port 8443."}]}]},
		{"id":"other","title":"Other project","kind":"subject","scope":"other","sections":[{"heading":"Port","paragraphs":[{"text":"The private test relay listens on port 9443."}]}]}
	]}`
	if err := knowledgefixture.Write(filepath.Join(b.library().Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	return b
}

func callQuotedRecall(t *testing.T, b *appBackend, method string, p any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return appwire.Call(b, method, raw)
}

func TestQuotedRecallBindsQuestionScopeAndSingleUse(t *testing.T) {
	// The Studio log recorded an empty answer and the usage/finish fields,
	// which are reproduced here as the provider response envelope.
	exhausted, err := os.ReadFile("testdata/quoted-recall/studio-reasoning-exhausted.json")
	if err != nil {
		t.Fatal(err)
	}
	var paid atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"deepseek/deepseek-v4.1-flash","name":"Fixture","context_length":65536,"supported_parameters":["reasoning"],"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
		case "/models/deepseek/deepseek-v4.1-flash/endpoints":
			_, _ = io.WriteString(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}}`)
		case "/chat/completions":
			paid.Add(1)
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "9443") {
				t.Error("unselected page was sent to the provider")
			}
			var request struct {
				Messages  []struct{ Content string }
				Reasoning struct{ Enabled *bool }
			}
			if err := json.Unmarshal(body, &request); err != nil {
				t.Error(err)
			} else if len(request.Messages) == 0 || !strings.Contains(request.Messages[0].Content, `"quote":`) {
				t.Error("recall prompt must name the quote JSON key in its output example")
			}
			if request.Reasoning.Enabled == nil || *request.Reasoning.Enabled {
				_, _ = w.Write(exhausted)
				return
			}
			_, _ = io.WriteString(w, `{"id":"fixture","model":"deepseek/deepseek-v4.1-flash","choices":[{"message":{"role":"assistant","content":"\u0060\u0060\u0060json\n{\"answer\":\"Port 8443.\",\"abstain\":false,\"citations\":[{\"page\":\"relay\",\"section_id\":\"s1\",\"quote\":\"The relay listens on port 8443.\"}]}\n\u0060\u0060\u0060"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":25,"cost":0.00011}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer endpoint.Close()
	b := setUpQuotedRecall(t, endpoint.URL, "fixture", "deepseek/deepseek-v4.1-flash")
	var current atomic.Int64
	current.Store(time.Now().UnixNano())
	b.now = func() time.Time { return time.Unix(0, current.Load()) }
	p := appwire.RecallRequest{Question: "Which port does the relay use?", Scope: appwire.RecallScope{Space: "personal", Pages: []string{"relay"}}}
	estimate := func() *appwire.RecallEstimate {
		t.Helper()
		out, err := callQuotedRecall(t, b, "knowledge.recall_estimate", p)
		if err != nil {
			t.Fatal(err)
		}
		return out.(*appwire.RecallEstimate)
	}
	quote := estimate()
	changed := p
	changed.Scope.Pages = []string{"other"}
	if _, err := callQuotedRecall(t, b, "knowledge.recall", appwire.RecallApproval{RecallRequest: changed, Quote: quote.Quote, Approve: true}); appwireCode(err) != appwire.CodeConflict {
		t.Fatalf("modified scope returned %v", err)
	}
	quote = estimate()
	if paid.Load() != 0 || quote.USD <= 0 {
		t.Fatalf("estimate was not free or priced: %+v. Calls: %d", quote, paid.Load())
	}
	approval := appwire.RecallApproval{RecallRequest: p, Quote: quote.Quote, Approve: true}
	out, err := callQuotedRecall(t, b, "knowledge.recall", approval)
	if err != nil {
		t.Fatal(err)
	}
	result := out.(*appwire.RecallResult)
	if result.Model != "deepseek/deepseek-v4.1-flash" || len(result.Citations) != 1 || result.Citations[0].Page != "relay" || result.Citations[0].SectionID != "s1" || result.Citations[0].Section != "Port" {
		t.Fatalf("unexpected recall result: %+v", result)
	}
	if _, err := callQuotedRecall(t, b, "knowledge.recall", approval); appwireCode(err) != appwire.CodeConflict || paid.Load() != 1 {
		t.Fatalf("replay returned %v, with %d calls", err, paid.Load())
	}
	quote = estimate()
	current.Store(quote.ExpiresAt.Add(time.Second).UnixNano())
	approval.Quote = quote.Quote
	if _, err := callQuotedRecall(t, b, "knowledge.recall", approval); appwireCode(err) != appwire.CodeConflict || paid.Load() != 1 {
		t.Fatalf("expired approval returned %v, with %d calls", err, paid.Load())
	}
}
