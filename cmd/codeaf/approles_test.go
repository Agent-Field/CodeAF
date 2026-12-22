package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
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
	var overcharge atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"fixture/role-writer","name":"Fixture","context_length":4096,"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
		case "/models/fixture/role-writer/endpoints":
			_, _ = io.WriteString(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000002","overrides":[{"completion":"0.000003"}]}}]}}`)
		case "/chat/completions":
			paid.Add(1)
			var request struct {
				MaxTokens int `json:"max_tokens"`
				Provider  struct {
					RequireParameters bool  `json:"require_parameters"`
					AllowFallbacks    *bool `json:"allow_fallbacks"`
					MaxPrice          struct {
						Prompt     float64  `json:"prompt"`
						Completion float64  `json:"completion"`
						Request    *float64 `json:"request"`
					} `json:"max_price"`
				} `json:"provider"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode paid request: %v", err)
			}
			prices := request.Provider.MaxPrice
			if request.MaxTokens <= 0 || request.MaxTokens > draftAnswerRoom || !request.Provider.RequireParameters ||
				request.Provider.AllowFallbacks == nil || *request.Provider.AllowFallbacks ||
				prices.Prompt != 1 || prices.Completion != 3 || prices.Request == nil || *prices.Request != 0 {
				t.Errorf("paid role request lacks quote limits: %+v", request)
			}
			cost := 0.00011
			if overcharge.Load() {
				cost = 0.4
			}
			_, _ = fmt.Fprintf(w, `{"id":"fixture","model":"fixture/role-writer","choices":[{"message":{"role":"assistant","content":"{\"name\":\"Proofreader\",\"instructions\":\"Check the spelling.\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":25,"cost":%g}}`, cost)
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
		return config.Config{ProfileDir: profile, APIKey: "fixture", BaseURL: config.DefaultBaseURL, Model: "fixture/role-writer", Models: models}, nil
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

	estimate, err = appwire.Call(b, "roles.build.estimate", json.RawMessage(`{"brief":"Make a proofreader","model":"fixture/role-writer"}`))
	if err != nil {
		t.Fatal(err)
	}
	price = estimate.(*appwire.RoleBuildEstimate)
	overcharge.Store(true)
	run, _ = json.Marshal(map[string]any{"estimate": price.ID, "approve": true})
	_, err = appwire.Call(b, "roles.build", run)
	var refusal *appwire.Error
	if !errors.As(err, &refusal) || refusal.Code != appwire.CodeQuoteOverrun {
		t.Fatalf("overrun returned %v", err)
	}
	charge, ok := refusal.Detail.(*provider.QuoteOverrun)
	if !ok || price.EstimatedUSD == nil || charge.QuoteID != price.ID || charge.Model != "fixture/role-writer" ||
		charge.ApprovedUSD != *price.EstimatedUSD || charge.CeilingUSD != *price.EstimatedUSD*1.25 || charge.ActualUSD != 0.4 {
		t.Fatalf("overrun detail: %+v", refusal.Detail)
	}
	if _, err = appwire.Call(b, "roles.build", run); appwireCode(err) != appwire.CodeConflict || paid.Load() != 2 {
		t.Fatalf("overrun approval replayed: calls=%d err=%v", paid.Load(), err)
	}
	if !session.FlushUsage() {
		t.Fatal("flush role usage")
	}
	today := time.Now().Format(time.DateOnly)
	ledger, err := b.SpendLedger(appwire.SpendLedgerAsk{Filter: appwire.SpendLedgerFilter{
		From: today, To: today, Model: "fixture/role-writer",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ledger.Totals.Calls != 2 || ledger.Totals.CostUSD == nil || *ledger.Totals.CostUSD != 0.40011 {
		t.Fatalf("role charges were not retained once each: %+v", ledger.Totals)
	}
}

func TestPersonalRoleSessionWaitsForFirstMessage(t *testing.T) {
	rec := newAppRecorder()
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	var mu sync.Mutex
	var opens, releases int
	b := newFakeBackend(rec, fakeOpener(conv, &opens, &releases, &mu))
	b.profileDir = t.TempDir()
	defer b.Close()
	got, err := b.RoleCreate(appwire.RoleCreate{Name: "Tester", Instructions: "Check the release."})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := b.RoleStart(appwire.RoleStart{ID: got.Role.ID})
	if err != nil {
		t.Fatal(err)
	}
	if agent.State != appwire.StateIdle {
		t.Fatalf("role started spending before Send: %s", agent.State)
	}
	if _, err = b.SendWith(agent.ID, "What is your name?", "", nil); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 5*time.Second, appTurnDone)
	conv.mu.Lock()
	defer conv.mu.Unlock()
	if len(conv.texts) != 1 || !strings.Contains(conv.texts[0], "Tester") || !strings.Contains(conv.texts[0], "Check the release.") || !strings.Contains(conv.texts[0], "What is your name?") {
		t.Fatalf("role instructions missing: %q", conv.texts)
	}
}
