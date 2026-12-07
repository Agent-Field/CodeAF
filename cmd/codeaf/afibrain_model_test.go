package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
)

// afiModelBackend is a backend whose settings name vendor/talker as the
// conversation's model, on a catalog that prices vendor/talker and
// vendor/brain and has never heard of vendor/unpriced. It also lists two
// floating aliases the way the router publishes them: ~vendor/brain-latest,
// whose own endpoint listing is empty and whose alias target vendor/brain-0731
// carries the real (dearer) endpoint rates, and ~vendor/orphan-latest, which
// names no target at all.
func afiModelBackend(t *testing.T) (*appBackend, string) {
	t.Helper()
	profile := appDayProfile(t)
	priced := map[string]bool{"vendor/talker": true, "vendor/brain": true}
	floating := map[string]bool{"~vendor/brain-latest": true, "~vendor/orphan-latest": true}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/models" {
			_, _ = io.WriteString(w, `{"data":[`+
				`{"id":"vendor/talker","name":"Talker","context_length":131072,"pricing":{"prompt":"0.000004","completion":"0.000008"}},`+
				`{"id":"vendor/brain","name":"Brain","context_length":131072,"pricing":{"prompt":"0.000001","completion":"0.000002"}},`+
				`{"id":"~vendor/brain-latest","canonical_slug":"~vendor/brain-latest","name":"Brain Latest","context_length":131072,"pricing":{"prompt":"0.000001","completion":"0.000002"},"alias_target":{"slug":"vendor/brain-0731","name":"Brain 0731"}},`+
				`{"id":"vendor/brain-0731","name":"Brain 0731","context_length":131072,"pricing":{"prompt":"0.000001","completion":"0.000002"}},`+
				`{"id":"~vendor/orphan-latest","name":"Orphan Latest","context_length":131072,"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
			return
		}
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/models/"), "/endpoints"); ok && priced[id] {
			_, _ = io.WriteString(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}}`)
			return
		}
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/models/"), "/endpoints"); ok && id == "vendor/brain-0731" {
			_, _ = io.WriteString(w, `{"data":{"endpoints":[`+
				`{"pricing":{"prompt":"0.000001","completion":"0.000002"}},`+
				`{"pricing":{"prompt":"0.000003","completion":"0.000009"}}]}}`)
			return
		}
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/models/"), "/endpoints"); ok && floating[id] {
			_, _ = io.WriteString(w, `{"data":{"endpoints":[]}}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(endpoint.Close)
	models := catalog.Load(t.Context(), catalog.Options{BaseURL: endpoint.URL, Dir: t.TempDir()})
	t.Cleanup(models.Close)
	b := newFakeBackend(newAppRecorder(), nil)
	b.profileDir = profile
	t.Cleanup(func() { _ = b.Close() })
	b.roleBuild.load = func() (config.Config, error) {
		return config.Config{ProfileDir: profile, APIKey: "fixture", BaseURL: endpoint.URL, Model: "vendor/talker", Models: models}, nil
	}
	return b, profile
}

// afiPin writes the models.roles row through the settings panel's own writer,
// which refuses a word that is not a role.
func afiPin(t *testing.T, profile, row string) {
	t.Helper()
	pins, found := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(config.KeyModelRoles)
	if !found {
		t.Fatalf("no settings row %q", config.KeyModelRoles)
	}
	if err := pins.Apply(row); err != nil {
		t.Fatalf("models.roles %q: %v", row, err)
	}
}

// THE BRAIN'S CALLS GO TO THE MODEL ITS ROLE IS BOUND TO. A models.roles pin
// for the afi role moves every brain call there, read on every call; with no
// pin the brain stays on the person's model, as before.
func TestAfiBrainRouteFollowsItsRolePin(t *testing.T) {
	b, profile := afiModelBackend(t)
	route := b.afiCompleterFor().route
	r, err := route(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Client.Model != "vendor/talker" {
		t.Fatalf("unpinned brain routes to %q, want the conversation's model", r.Client.Model)
	}

	afiPin(t, profile, "afi:vendor/brain")
	r, err = route(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Client.Model != "vendor/brain" || r.Rates.Output <= 0 {
		t.Fatalf("pinned brain routes to %q at %+v, want vendor/brain priced", r.Client.Model, r.Rates)
	}

	afiPin(t, profile, "")
	if r, err = route(context.Background()); err != nil || r.Client.Model != "vendor/talker" {
		t.Fatalf("after the pin is cleared the brain routes to %q, %v", r.Client.Model, err)
	}

	// Like every background seat, an unpinned brain takes a small-work row
	// the person wrote; its own pin still outranks that row.
	small, found := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(config.KeyTierLowModel)
	if !found {
		t.Fatalf("no settings row %q", config.KeyTierLowModel)
	}
	if err := small.Apply("vendor/brain"); err != nil {
		t.Fatal(err)
	}
	if r, err = route(context.Background()); err != nil || r.Client.Model != "vendor/brain" {
		t.Fatalf("with a small-work row the brain routes to %q, %v", r.Client.Model, err)
	}
	afiPin(t, profile, "afi:vendor/talker")
	if r, err = route(context.Background()); err != nil || r.Client.Model != "vendor/talker" {
		t.Fatalf("a pin under a small-work row routes to %q, %v", r.Client.Model, err)
	}
}

// A PIN NEVER BUYS A WAY PAST THE PRICE CHECK: a bound model with no
// published price is refused before anything is quoted or sent.
func TestAfiBrainRouteRefusesAnUnpricedPin(t *testing.T) {
	b, profile := afiModelBackend(t)
	afiPin(t, profile, "afi:vendor/unpriced")
	_, err := b.afiCompleterFor().route(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no available price") {
		t.Fatalf("an unpriced pinned model was routed: %v", err)
	}
}

// A FLOATING ALIAS IS PRICED AS THE MODEL IT POINTS AT. The router lists no
// endpoints under an alias, so its quote is read from the alias target's
// endpoint listing, at the dearest rate there; the call itself still names the
// alias, which the router floats.
func TestAfiBrainRoutePricesAFloatingAliasByItsTarget(t *testing.T) {
	b, profile := afiModelBackend(t)
	afiPin(t, profile, "afi:~vendor/brain-latest")
	r, err := b.afiCompleterFor().route(context.Background())
	if err != nil {
		t.Fatalf("a floating alias with a priced target was refused: %v", err)
	}
	if r.Client.Model != "~vendor/brain-latest" {
		t.Fatalf("the brain sends to %q, want the alias as chosen", r.Client.Model)
	}
	if r.Rates.Input != 0.000003 || r.Rates.Output != 0.000009 {
		t.Fatalf("alias quoted at %+v, want the target's dearest endpoint rates", r.Rates)
	}
}

// AN ALIAS NOBODY CAN RESOLVE IS STILL REFUSED: with no alias target there is
// no endpoint listing to price it from, and nothing is spent unpriced.
func TestAfiBrainRouteRefusesAnAliasWithNoTarget(t *testing.T) {
	b, profile := afiModelBackend(t)
	afiPin(t, profile, "afi:~vendor/orphan-latest")
	_, err := b.afiCompleterFor().route(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no available price") {
		t.Fatalf("an alias with no target was routed: %v", err)
	}
}

type afiStatusBrain struct{ wire.Brain }

func (afiStatusBrain) Status(context.Context, ab.Scope) (wire.Status, error) {
	return wire.Status{Model: "vendor/stale", CapUSD: 0.5}, nil
}

// AFI.BRAIN.STATUS NAMES THE MODEL THE BRAIN'S CALLS RESOLVE TO, read when it
// is asked, not the conversation's default named at start.
func TestAfiBrainStatusNamesTheModelItsCallsResolve(t *testing.T) {
	profile := appDayProfile(t)
	raw, err := json.Marshal(map[string]any{config.KeyChatModel: "vendor/talker"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "config.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := afiModelNow(); got != "vendor/talker" {
		t.Fatalf("unpinned brain model %q, want the conversation's", got)
	}
	afiPin(t, profile, "afi:vendor/brain")
	if got := afiModelNow(); got != "vendor/brain" {
		t.Fatalf("pinned brain model %q, want vendor/brain", got)
	}

	var started AfiDeps
	useAfiFactories(t, func(d AfiDeps) (wire.Brain, wire.HomeWriter) { started = d; return afiStatusBrain{}, nil }, nil)
	model := "vendor/brain"
	o := afiTestOptions(t, nil, afiNoGoogle)
	o.Model, o.ModelNow = "", func() string { return model }
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	if started.Model != "vendor/brain" {
		t.Fatalf("the brain started naming %q", started.Model)
	}
	b := &appBackend{}
	b.afi.Store(h)
	model = "vendor/later"
	brain, on := b.AfiBrain()
	if !on {
		t.Fatal("no brain")
	}
	s, err := brain.Status(context.Background(), ab.ScopePersonal)
	if err != nil || s.Model != "vendor/later" || s.CapUSD != 0.5 {
		t.Fatalf("status %+v, %v; want the model resolved now, the rest as the brain said", s, err)
	}
}
