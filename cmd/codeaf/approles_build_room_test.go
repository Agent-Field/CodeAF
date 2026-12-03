package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
)

// OWNER NOTE N3: Draft with Afi on New role failed with "Couldn't draft the
// role" because the draft was held to 1,024 tokens and a thinking model's JSON
// was cut. The draft is priced and sent with room for a whole answer; the
// approved estimate (money) stays the only guard.
func TestARoleDraftHasRoomForAThinkingModelsWholeAnswer(t *testing.T) {
	profile := appDayProfile(t)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"fixture/thinker","name":"Fixture","context_length":131072,"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
		case "/models/fixture/thinker/endpoints":
			_, _ = io.WriteString(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}}`)
		case "/chat/completions":
			var request struct {
				MaxTokens int `json:"max_tokens"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			// The model thinks for 3,000 tokens before it answers: a smaller
			// bound cuts the JSON at its limit.
			content, finish := `{\"name\":\"Release captain\",\"instructions\":\"Ship`, "length"
			if request.MaxTokens > 3000 {
				content, finish = `{\"name\":\"Release captain\",\"instructions\":\"Ship on Fridays.\"}`, "stop"
			}
			_, _ = fmt.Fprintf(w, `{"id":"fixture","model":"fixture/thinker","choices":[{"message":{"role":"assistant","content":"%s"},"finish_reason":"%s"}],"usage":{"prompt_tokens":60,"completion_tokens":3025,"cost":0.0061}}`, content, finish)
		default:
			http.NotFound(w, r)
		}
	}))
	defer endpoint.Close()
	models := catalog.Load(t.Context(), catalog.Options{BaseURL: endpoint.URL, Dir: t.TempDir()})
	defer models.Close()
	b := newFakeBackend(newAppRecorder(), nil)
	b.profileDir = profile
	defer b.Close()
	address, err := url.Parse(endpoint.URL)
	if err != nil {
		t.Fatal(err)
	}
	b.roleBuild.transport = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = address.Scheme, address.Host
		clone.URL.Path = strings.TrimPrefix(clone.URL.Path, "/api/v1")
		return http.DefaultTransport.RoundTrip(clone)
	})}
	b.roleBuild.load = func() (config.Config, error) {
		return config.Config{ProfileDir: profile, APIKey: "fixture", BaseURL: config.DefaultBaseURL, Model: "fixture/thinker", Models: models}, nil
	}
	estimate, err := appwire.Call(b, "roles.build.estimate", json.RawMessage(`{"brief":"Make a release captain","model":"fixture/thinker"}`))
	if err != nil {
		t.Fatal(err)
	}
	price := estimate.(*appwire.RoleBuildEstimate)
	run, _ := json.Marshal(map[string]any{"estimate": price.ID, "approve": true})
	got, err := appwire.Call(b, "roles.build", run)
	if err != nil {
		t.Fatalf("the role draft failed: %v", err)
	}
	if draft := got.(*appwire.RoleBuildResult).Draft; draft.Name != "Release captain" || draft.Instructions != "Ship on Fridays." {
		t.Fatalf("draft = %+v", draft)
	}
}
