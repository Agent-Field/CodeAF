package serve_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestStartNowChatHandoffQuotesBeforeCreatingAndReplaysTheQueuedJob(t *testing.T) {
	f := newV2Jobs(t)
	desk, err := lease.Open(f.st, f.cfg.LeaseOptions)
	if err != nil {
		t.Fatal(err)
	}
	real := factory.LocalSeam(f.st, now, factory.WithRunner(lease.NewDoors(desk)))
	f.seam.NewJob = real.NewJob
	f.seam.NewJobQueued = real.NewJobQueued
	reopenJobs(t, f)
	assignee := "sam"
	body := api.NewJob{
		Repo: "acme/api", Title: "Investigate", Text: "Conversation context: retained text",
		Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"},
		Assignee: &assignee, Start: "now",
	}
	const clientID = "6713e10a-fb0b-443e-b9b1-2b3f15cb4c53"
	request := func(path, key string, p api.NewJob, want int, out any) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "http://localhost"+path, strings.NewReader(string(raw)))
		r.RemoteAddr = "127.0.0.1:60000"
		r.Header.Set(api.JobCreateClientIDHeader, key)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		checkJSON(t, w, want)
		if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("body = %s", w.Body)
		}
	}
	request("/v1/jobs", "f7883475-053e-4d67-8f08-4ee5cbf57918", body, http.StatusUnprocessableEntity, nil)
	const expiredID = "100c9875-444f-4ac5-acf5-d3b6d665988c"
	var expired api.ChatHandoffQuote
	request(api.ChatHandoffQuotePath, expiredID, body, http.StatusOK, &expired)
	stale := body
	stale.HandoffQuote = expired.ID
	f.clock.Store(now.Add(3 * time.Minute).UnixNano())
	request("/v1/jobs", expiredID, stale, http.StatusConflict, nil)

	var q api.ChatHandoffQuote
	request(api.ChatHandoffQuotePath, clientID, body, http.StatusOK, &q)
	if q.ID == "" || q.CapUSD != 4 || q.ExpiresAt.IsZero() {
		t.Fatalf("handoff quote = %+v", q)
	}
	bad := body
	bad.Title, bad.HandoffQuote = "Different", q.ID
	request("/v1/jobs", "1db2bf2a-c137-4c1e-b82f-d61eef2a9d03", bad, http.StatusConflict, nil)
	if items, err := f.st.List(); err != nil || len(items) != 0 {
		t.Fatalf("refusal or quote created items: %+v, %v", items, err)
	}
	body.HandoffQuote = q.ID
	var first, replay api.JobCreated
	request("/v1/jobs", clientID, body, http.StatusCreated, &first)
	f.clock.Store(now.Add(6 * time.Minute).UnixNano())
	request("/v1/jobs", clientID, body, http.StatusCreated, &replay)
	changed := body
	changed.Title = "Changed after queue"
	request("/v1/jobs", clientID, changed, http.StatusConflict, nil)
	items, err := f.st.List()
	if err != nil || len(items) != 1 || first.ID != items[0].ID || first.ID != replay.ID || first.ClientID != clientID {
		t.Fatalf("receipts %+v %+v, items %+v, %v", first, replay, items, err)
	}
	it := items[0]
	if it.State != factory.StateQueued || it.Ask.FromRef.ID != "chat" || it.Ask.Text != body.Text || it.Cap != q.CapUSD || it.StartRules == nil || it.Stream == nil || it.House == nil {
		t.Fatalf("initial document was not the queued handoff: %+v", it)
	}
}
