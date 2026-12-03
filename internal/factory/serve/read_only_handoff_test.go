package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A READ-ONLY ASK HANDED OFF INTO AN ORGANIZATION'S WORKSTREAM, PRICED, IS
// HELD THERE TOO (integrator review): the hold made the job wait on its
// person, and the workstream's admission took only a queued job, so the
// handoff failed after its quote was spent. It is admitted held, joins the
// workstream, and is not started.
func TestAReadOnlyQuotedWorkstreamHandoffIsAdmittedHeld(t *testing.T) {
	sc := newOrgRepoScene(t, func(s *factory.Seam, st *store.Store) {
		desk, err := lease.Open(st, lease.Options{})
		if err != nil {
			t.Fatal(err)
		}
		real := factory.LocalSeam(st, time.Now(), factory.WithRunner(lease.NewDoors(desk)))
		s.Launch, s.NewJobQueued = real.Launch, real.NewJobQueued
	})
	sc.turnOn(t, "acme/api")
	assignee := "abir"
	body := api.NewJob{Repo: "acme/api", Title: "Review retries", Text: "Look over the retry code and report what you find. Make no changes.",
		Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"},
		Start: "now", Workstream: sc.ws.ID, Assignee: &assignee}
	const client = "0b0f4f2e-5d5c-4a43-9d38-3b0f9f8d6a11"
	post := func(path string, want int, out any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+sc.abir)
		r.Header.Set(api.JobCreateClientIDHeader, client)
		w := httptest.NewRecorder()
		sc.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s = %d, want %d: %s", path, w.Code, want, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var q api.ChatHandoffQuote
	post(api.ChatHandoffQuotePath, http.StatusOK, &q)
	body.HandoffQuote = q.ID
	var made api.JobCreated
	post("/v1/jobs", http.StatusCreated, &made)
	it, err := sc.st.Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !factory.ReadOnlyHeld(it) || it.Stream != nil {
		t.Fatalf("the handed-off job is %s/%s with stream %v; want held for its person, not started", it.State, it.QKind, it.Stream != nil)
	}
	ws, _, err := sc.st.Workstream(sc.ws.ID)
	if err != nil || !slices.Contains(ws.Jobs, made.ID) {
		t.Fatalf("the held job is not in its workstream: %v %v", ws.Jobs, err)
	}
}
