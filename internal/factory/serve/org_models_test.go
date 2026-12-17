package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

func ptrFloat(v float64) *float64 { return &v }

// AN ORGANIZATION SERVER LISTS ITS PROVIDER'S TEXT MODELS FOR ITS OPERATOR
// ONLY, caches the list for ten minutes, refuses members and guests in words,
// returns 503 when the catalog cannot be read, and leaves the route unmounted
// on solo and in-app servers.
func TestOrgModelsRouteAccessCachingAndErrors(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f

	// Member (ordinary invite) and guest (project-only invite).
	_, memberGate := o.invite(t, o.priya, api.InviteNew{Name: "Abir"}, 201)
	abir := signInHandle(t, f.h, o.g, &f.now, "abir", memberGate)
	_, guestGate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	vera := signInHandle(t, f.h, o.g, &f.now, "vera", guestGate)

	// Nil OrgModels answers 503 with the plain sentence for the operator.
	w := identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "This organization couldn't list its models right now. Try again in a moment.") {
		t.Fatalf("nil OrgModels = %d %s", w.Code, w.Body)
	}

	// Member gets 403 in words; guest gets the guest refusal.
	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", abir, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only the operator") {
		t.Fatalf("member = %d %s", w.Code, w.Body)
	}
	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", vera, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), guestRefusal) {
		t.Fatalf("guest = %d %s", w.Code, w.Body)
	}

	// Failed fetch answers 503 and is NOT cached.
	var calls atomic.Int32
	failNext := true
	f.h.config.OrgModels = func(ctx context.Context, key string) ([]api.OrgModel, error) {
		calls.Add(1)
		if failNext {
			return nil, errors.New("upstream down")
		}
		return []api.OrgModel{
			{
				ID:                   "anthropic/claude-sonnet-4.5",
				Name:                 "Claude Sonnet 4.5",
				ContextLength:        200000,
				PromptUSDPerMTok:     ptrFloat(3),
				CompletionUSDPerMTok: ptrFloat(15),
			},
			{
				ID:   "openrouter/auto",
				Name: "Auto",
			},
		}, nil
	}

	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "This organization couldn't list its models right now. Try again in a moment.") {
		t.Fatalf("failed fetch = %d %s", w.Code, w.Body)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls after failed fetch = %d, want 1", calls.Load())
	}

	// Next call retries because the failure was not cached, then succeeds.
	failNext = false
	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("operator fetch = %d %s", w.Code, w.Body)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls after retry = %d, want 2", calls.Load())
	}
	var got api.OrgModels
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != modelsource.DefaultID || len(got.Models) != 2 {
		t.Fatalf("got = %+v", got)
	}
	if got.Models[0].ID != "anthropic/claude-sonnet-4.5" || got.Models[0].ContextLength != 200000 ||
		got.Models[0].PromptUSDPerMTok == nil || *got.Models[0].PromptUSDPerMTok != 3 ||
		got.Models[0].CompletionUSDPerMTok == nil || *got.Models[0].CompletionUSDPerMTok != 15 {
		t.Fatalf("first model = %+v", got.Models[0])
	}
	// Unknown numbers are omitted from JSON rather than sent as zero.
	var raw struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"context_length", "prompt_usd_per_mtok", "completion_usd_per_mtok"} {
		if _, present := raw.Models[1][field]; present {
			t.Errorf("unknown field %q was serialized on openrouter/auto: %v", field, raw.Models[1])
		}
	}

	// Second call within the cache TTL does NOT call OrgModels again.
	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
	if w.Code != http.StatusOK || calls.Load() != 2 {
		t.Fatalf("cached call = %d calls=%d, want 200 calls=2", w.Code, calls.Load())
	}

	// After 10 minutes, the cache expires and refreshes.
	f.now = f.now.Add(11 * time.Minute)
	w = identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
	if w.Code != http.StatusOK || calls.Load() != 3 {
		t.Fatalf("after TTL = %d calls=%d, want 200 calls=3", w.Code, calls.Load())
	}
}

// Concurrent callers share one in-flight catalog fetch rather than fanning out.
func TestOrgModelsSharesSingleFlightFetch(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	f.h.config.OrgModels = func(ctx context.Context, key string) ([]api.OrgModel, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return []api.OrgModel{{ID: "deepseek/deepseek-v4.1-flash"}}, nil
	}

	var wg sync.WaitGroup
	codes := make([]int, 3)
	for i := range codes {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx > 0 {
				select {
				case <-started:
				case <-time.After(2 * time.Second):
					return
				}
			}
			w := identityRequest(f.h, http.MethodGet, "/v1/org/models", "", o.priya, nil)
			codes[idx] = w.Code
		}(i)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		wg.Wait()
		t.Fatal("OrgModels was never called")
	}
	time.Sleep(15 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent calls triggered %d fetches, want 1", calls.Load())
	}
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("caller %d got %d, want 200", i, code)
		}
	}
}

// Solo and in-app servers do not mount GET /v1/org/models and do not list
// org_models in /v1/features; a team server with a store does both.
func TestOrgModelsMountedAndAdvertisedOnlyOnTeamServers(t *testing.T) {
	org := newWSOrg(t)
	var got api.Features
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, http.StatusOK, &got)
	if !slices.Contains(got.Features, api.FeatureOrgModels) {
		t.Fatalf("team server did not advertise %q: %v", api.FeatureOrgModels, got.Features)
	}

	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, http.StatusOK, &got)
	if slices.Contains(got.Features, api.FeatureOrgModels) {
		t.Fatalf("solo server advertised %q: %v", api.FeatureOrgModels, got.Features)
	}
	solo.request(t, http.MethodGet, "/v1/org/models", "operator-secret", nil, http.StatusNotFound, nil)

	// In-app server: not mounted even if Mode were team.
	appH := New(factory.Seam{}, Config{Mode: api.FactoryTeam, ServedBy: "app", AccessToken: "app-secret", Store: solo.st})
	defer appH.Close()
	w := identityRequest(appH, http.MethodGet, "/v1/org/models", "", "app-secret", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("in-app /v1/org/models = %d %s, want 404", w.Code, w.Body)
	}
	w = identityRequest(appH, http.MethodGet, "/v1/features", "", "app-secret", nil)
	got = api.Features{}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("in-app features = %d %s", w.Code, w.Body)
	}
	if slices.Contains(got.Features, api.FeatureOrgModels) {
		t.Fatalf("in-app server advertised %q: %v", api.FeatureOrgModels, got.Features)
	}
}

// PATCH /v1/spending checks default_model and repo_models against the org's
// catalog when available, stores the catalog's spelling, and falls open when
// the catalog cannot be read.
func TestSpendingValidatesOrgModelsWhenCatalogAvailable(t *testing.T) {
	o := newWSOrg(t)
	o.h.config.OrgModels = func(ctx context.Context, key string) ([]api.OrgModel, error) {
		return []api.OrgModel{
			{ID: "anthropic/claude-sonnet-4.5"},
			{ID: "deepseek/deepseek-v4.1-flash"},
		}, nil
	}

	// Unknown default_model is refused with 400 and the naming sentence, pre-mutation.
	w := o.raw(t, "owner", http.MethodPatch, "/v1/spending", map[string]any{"default_model": "vendor/not-offered"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown default_model = %d %s, want 400", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), "vendor/not-offered is not a model this organization offers.") {
		t.Fatalf("unknown default_model body = %s", w.Body)
	}
	if got := w.Header().Get(api.PhaseHeader); got != api.PhasePreMutation {
		t.Fatalf("phase header = %q, want %q", got, api.PhasePreMutation)
	}

	// Unknown repo_models entry is refused the same way.
	w = o.raw(t, "owner", http.MethodPatch, "/v1/spending", map[string]any{"repo_models": map[string]string{"acme/api": "vendor/unknown-repo-model"}})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "vendor/unknown-repo-model is not a model this organization offers.") {
		t.Fatalf("unknown repo_models = %d %s, want 400", w.Code, w.Body)
	}

	// Case-insensitive match succeeds and stores the catalog's own spelling.
	var saved api.Spending
	o.do(t, "owner", http.MethodPatch, "/v1/spending", -1, map[string]any{
		"default_model": "Anthropic/Claude-Sonnet-4.5",
		"repo_models":   map[string]string{"acme/api": "DEEPSEEK/DeepSeek-V4.1-Flash"},
	}, http.StatusOK, &saved)
	if saved.DefaultModel != "anthropic/claude-sonnet-4.5" {
		t.Fatalf("saved default_model = %q, want catalog spelling", saved.DefaultModel)
	}
	if saved.RepoModels["acme/api"] != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("saved repo_models = %+v, want catalog spelling", saved.RepoModels)
	}

	// Clearing default_model with "" still works.
	saved = api.Spending{}
	o.do(t, "owner", http.MethodPatch, "/v1/spending", -1, map[string]any{"default_model": ""}, http.StatusOK, &saved)
	if saved.DefaultModel != "" {
		t.Fatalf("cleared default_model = %q, want empty", saved.DefaultModel)
	}

	// When the catalog cannot be read, accept the write as today (never block an admin).
	o2 := newWSOrg(t)
	o2.h.config.OrgModels = func(ctx context.Context, key string) ([]api.OrgModel, error) {
		return nil, errors.New("catalog unreachable")
	}
	saved = api.Spending{}
	o2.do(t, "owner", http.MethodPatch, "/v1/spending", -1, map[string]any{"default_model": "vendor/any-model"}, http.StatusOK, &saved)
	if saved.DefaultModel != "vendor/any-model" {
		t.Fatalf("when catalog fails, saved = %q, want vendor/any-model", saved.DefaultModel)
	}
}
