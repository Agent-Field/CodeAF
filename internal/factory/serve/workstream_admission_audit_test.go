package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// admitHandoffBeforeItsEffects hands words off into the scene's workstream
// and leaves the admission committed and its job published, with the
// admission's effects (its activity) still waiting to be recovered: the
// first publication fails, and a later queue pass publishes the job alone.
func admitHandoffBeforeItsEffects(t *testing.T, words, client string) (*orgRepoScene, factory.Item) {
	t.Helper()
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
	body := api.NewJob{Repo: "acme/api", Title: "Retry deliveries", Text: words,
		Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"},
		Start: "now", Workstream: sc.ws.ID, Assignee: &assignee}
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
	lock := filepath.Join(sc.st.Root(), "1.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	post("/v1/jobs", http.StatusInternalServerError, nil)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	sc.st.RecoverQueuedWorkstreamJobs()
	it, err := sc.st.Get(1)
	if err != nil {
		t.Fatalf("the admitted job was not published: %v", err)
	}
	return sc, it
}

// recoverHandoffAudit asks for the create's status, which finishes the
// admission's effects, and counts the activity they left for job.
func recoverHandoffAudit(t *testing.T, sc *orgRepoScene, client string, job int) (added, autoStarted int) {
	t.Helper()
	var status api.JobCreateStatus
	w := sc.do(http.MethodGet, "/v1/jobs/create-status?client_id="+client, sc.abir, nil, "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &status) != nil || status.State != "created" || status.Job != job {
		t.Fatalf("recovery status = %d %s", w.Code, w.Body)
	}
	events, err := sc.cfg.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Kind == record.WorkstreamChanged && e.Verb == "added job" && e.Object == "workstream:"+sc.ws.ID {
			added++
		}
		if e.Kind == record.AutoStarted && e.Job == job {
			autoStarted++
		}
	}
	return added, autoStarted
}

// A HANDOFF ADMITTED HELD STAYS HELD IN ITS AUDIT: its person starts it before
// the admission's activity is recovered, and the recovery still does not say
// the factory started it without asking.
func TestAHandoffAdmittedHeldIsNotRecoveredAsAutoStartedOnceItsPersonStartsIt(t *testing.T) {
	const client = "5f7d3c2a-8b1e-4c6d-9a0f-1e2d3c4b5a69"
	sc, it := admitHandoffBeforeItsEffects(t, "Look over the retry code and report what you find. Make no changes.", client)
	if !factory.ReadOnlyHeld(it) {
		t.Fatalf("the job was admitted %s/%s; want held for its person", it.State, it.QKind)
	}
	if err := sc.st.Update(it.ID, func(cur *factory.Item) error {
		cur.State, cur.QKind, cur.AskedFirstReason, cur.Question = factory.StateQueued, "", "", ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	added, autoStarted := recoverHandoffAudit(t, sc, client, it.ID)
	if added != 1 || autoStarted != 0 {
		t.Fatalf("recovered audit = added %d, auto-started %d; want added 1, auto-started 0", added, autoStarted)
	}
}

// A HANDOFF ADMITTED QUEUED STAYS AUTO-STARTED IN ITS AUDIT: it is held for its
// person before the admission's activity is recovered, and the recovery still
// says the factory started it without asking, once.
func TestAHandoffAdmittedQueuedIsRecoveredAsAutoStartedOnceItIsHeldLater(t *testing.T) {
	const client = "9c1b2a3d-4e5f-4a6b-8c7d-0e1f2a3b4c5d"
	sc, it := admitHandoffBeforeItsEffects(t, "Saved conversation", client)
	if it.State != factory.StateQueued {
		t.Fatalf("the job was admitted %s; want queued", it.State)
	}
	if err := sc.st.Update(it.ID, func(cur *factory.Item) error {
		cur.State, cur.QKind, cur.AskedFirstReason = factory.StateNeedsYou, factory.QKindAskFirst, factory.ReadOnlyHoldReason
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	added, autoStarted := recoverHandoffAudit(t, sc, client, it.ID)
	if added != 1 || autoStarted != 1 {
		t.Fatalf("recovered audit = added %d, auto-started %d; want added 1, auto-started 1", added, autoStarted)
	}
}
