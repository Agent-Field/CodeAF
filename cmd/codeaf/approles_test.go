package main

import (
	"encoding/json"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestSavedRoleStartsTheFirstTurnWithItsSetup(t *testing.T) {
	folder := resolvedTempDir(t)
	rec := newAppRecorder()
	conv := &postureConversation{fakeConversation: fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}}
	var mu sync.Mutex
	var opens, releases int
	open := fakeOpener(&conv.fakeConversation, &opens, &releases, &mu)
	b := newFakeBackend(rec, func(ask appOpenAsk) (*appConn, error) {
		c, err := open(ask)
		if c != nil {
			c.Conv = conv
		}
		return c, err
	})
	b.profileDir = t.TempDir()
	defer b.Close()
	raw, _ := json.Marshal(map[string]any{"name": "Researcher", "instructions": "Cite primary sources.", "effort": "high", "folder": folder, "budget_usd": 0.75})
	value, err := appwire.Call(b, "roles.create", raw)
	if err != nil {
		t.Fatal(err)
	}
	role := value.(*appwire.RoleResult).Role
	patch, _ := json.Marshal(map[string]any{"id": role.ID, "posture": "guardian"})
	if _, err = appwire.Call(b, "roles.update", patch); err != nil {
		t.Fatal(err)
	}
	value, err = appwire.Call(b, "roles.catalog", nil)
	if err != nil {
		t.Fatal(err)
	}
	catalogRoles := value.(*appwire.RolesResult).Roles
	if len(catalogRoles) != 3 {
		t.Fatalf("catalog %+v", catalogRoles)
	}
	for _, r := range catalogRoles {
		if !r.BuiltIn || r.Instructions == "" {
			t.Fatalf("invalid built-in role %+v", r)
		}
	}
	ask, _ := json.Marshal(map[string]any{"id": role.ID, "ask": map[string]any{"text": "Look up the policy", "budget_usd": 15}})
	started, err := appwire.Call(b, "roles.start", ask)
	if err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 5*time.Second, appTurnDone)
	conv.mu.Lock()
	defer conv.mu.Unlock()
	if conv.rail != 0.75 || conv.dialEffort != "high" || conv.posture != "guardian" || len(conv.texts) != 1 || !strings.Contains(conv.texts[0], "Cite primary sources.") {
		t.Fatalf("role setup not applied: rail=%v effort=%s posture=%s sent=%q result=%+v", conv.rail, conv.dialEffort, conv.posture, conv.texts, started)
	}
}

func TestRoleBuildNeedsAnUnspentApprovalForItsEstimate(t *testing.T) {
	profile := appDayProfile(t)
	var paid atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"fixture/role-writer","name":"Fixture","context_length":4096,"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
		case "/models/fixture/role-writer/endpoints":
			_, _ = io.WriteString(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000002","overrides":[{"completion":"0.000003"}]}}]}}`)
		case "/chat/completions":
			paid.Add(1)
			_, _ = io.WriteString(w, `{"id":"fixture","model":"fixture/role-writer","choices":[{"message":{"role":"assistant","content":"{\"name\":\"Proofreader\",\"instructions\":\"Check the spelling.\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":25,"cost":0.00011}}`)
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
	b.roleBuild.load = func() (config.Config, error) {
		return config.Config{ProfileDir: profile, APIKey: "fixture", BaseURL: endpoint.URL, Model: "fixture/role-writer", Models: models}, nil
	}
	estimate, err := appwire.Call(b, "roles.build.estimate", json.RawMessage(`{"brief":"Make a proofreader","model":"fixture/role-writer"}`))
	if err != nil {
		t.Fatal(err)
	}
	price := estimate.(*appwire.RoleBuildEstimate)
	if price.ID == "" || price.EstimatedUSD == nil || *price.EstimatedUSD < 0.003 || paid.Load() != 0 {
		t.Fatalf("estimate=%+v calls=%d", price, paid.Load())
	}
	run, _ := json.Marshal(map[string]any{"estimate": price.ID})
	if _, err = appwire.Call(b, "roles.build", run); err == nil || paid.Load() != 0 {
		t.Fatalf("unapproved build called model: %v", err)
	}
	run, _ = json.Marshal(map[string]any{"estimate": price.ID, "approve": true})
	got, err := appwire.Call(b, "roles.build", run)
	if err != nil {
		t.Fatal(err)
	}
	result := got.(*appwire.RoleBuildResult)
	if result.ServedModel != "fixture/role-writer" {
		t.Fatalf("provider served %+v", result)
	}
	draft := result.Draft
	if draft.Name != "Proofreader" || draft.Instructions != "Check the spelling." || paid.Load() != 1 {
		t.Fatalf("draft=%+v calls=%d", draft, paid.Load())
	}
	if _, err = appwire.Call(b, "roles.build", run); err == nil || paid.Load() != 1 {
		t.Fatalf("replayed approval called model: %v", err)
	}
}
