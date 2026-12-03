package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestModelAvailabilityRefusesOnlyTheObservedRoute(t *testing.T) {
	_, workspace := wakeEnvironment(t, resolvedTempDir(t))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"Model not found","code":"model_not_found"}}`))
	}))
	t.Cleanup(upstream.Close)
	t.Setenv("CODEAF_BASE_URL", upstream.URL)

	b, w, rec := newScopeWire(t)
	agent, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	read := func(model, want string) {
		t.Helper()
		raw, e := w.call("models.availability", map[string]any{"agent": agent.ID, "model": model})
		if e != nil {
			t.Fatal(e)
		}
		var got struct {
			Model, Provider, State string
		}
		if err := json.Unmarshal(raw, &got); err != nil || got.Model != model || got.State != want ||
			(want == "unavailable" && got.Provider == "") {
			t.Fatalf("availability = %s, %v, want %q", raw, err, want)
		}
	}
	read(agent.Model, "unknown")
	params := map[string]any{"id": agent.ID, "text": "test route"}
	if _, e := w.call("agents.send", params); e != nil {
		t.Fatal(e)
	}
	rec.waitFor(t, 30*time.Second, func(name string, data any) bool {
		got, ok := data.(session.ModelAvailability)
		return name == appwire.EventModelAvailability && ok && got.Model == agent.Model && got.State == "unavailable" && got.Provider != ""
	})
	rec.waitFor(t, 30*time.Second, appTurnDone)
	read(agent.Model, "unavailable")
	read("other/route", "unknown")
	params["text"] = "keep this draft"
	if _, e := w.call("agents.send", params); e == nil || e.Code != "model_unavailable" {
		t.Fatalf("send on the known unavailable route = %v", e)
	}
	raw, e := w.call("agents.entries", map[string]any{"id": agent.ID})
	if e != nil {
		t.Fatal(e)
	}
	var page struct {
		Entries []appwire.Entry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	for _, entry := range page.Entries {
		if entry.Text == "keep this draft" {
			t.Fatalf("an unavailable model accepted the draft: %+v", entry)
		}
	}
}
