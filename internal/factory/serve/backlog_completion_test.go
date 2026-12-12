package serve_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestBacklogCompletionKeepsReasonWithoutAReport(t *testing.T) {
	for _, reason := range []string{"This machine could not start the job.", "Could not confirm Stop before publishing.", "Job budget reached.", ""} {
		t.Run(reason, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg := config
			cfg.Store = st
			cfg.PullWait = 150 * time.Millisecond
			handler := serve.New(factory.Seam{GitHub: func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "sam"}, nil }, Load: func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err }}, cfg)
			t.Cleanup(handler.Close)
			request := func(method, path, credential string, body, out any, status int) {
				t.Helper()
				raw, _ := json.Marshal(body)
				req := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(raw))
				req.RemoteAddr = "127.0.0.1:1234"
				if credential != "" {
					req.Header.Set("Authorization", "Bearer "+credential)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != status {
					t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
				}
				if out != nil {
					if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
						t.Fatal(err)
					}
				}
			}
			job, err := st.Create(factory.Item{Title: "start", Repo: "owner/repo", State: factory.StateQueued, Assignee: "sam"})
			if err != nil {
				t.Fatal(err)
			}
			var worker api.WorkerAttached
			request("POST", "/v1/workers/attach", "", api.WorkerAttach{Name: "runner", Handle: "sam"}, &worker, 201)
			var pulled api.WorkerPull
			request("GET", "/v1/workers/pull", worker.Credential, nil, &pulled, 200)
			request("POST", "/v1/workers/leases/"+pulled.Lease.ID+"/done", worker.Credential, api.WorkerDone{State: api.StateBacklog, Reason: reason}, nil, 200)
			var got api.Job
			request("GET", fmt.Sprintf("/v1/jobs/%d", job.ID), "", nil, &got, 200)
			saved, err := st.Get(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.State != api.StateBacklog || saved.Stream == nil || len(saved.Stream.Log) != 1 || strings.TrimSpace(saved.Stream.Log[0].Text) == "" {
				t.Fatalf("completion must have exactly one reason in its log: state=%s", got.State)
			}
			if reason != "" && saved.Stream.Log[0].Text != reason {
				t.Fatalf("completion reason=%q; want %q", saved.Stream.Log[0].Text, reason)
			}
		})
	}
}

func TestExpiredWorkerCompletionReasonCannotChangeReplacementRun(t *testing.T) {
	f := workerSetup(t)
	job := f.add(t, "sam")
	worker := f.attach(t, "sam")
	old := f.pull(t, worker)
	f.clock.Add(int64(lease.DefaultTTL))
	f.request(t, "GET", "/v1/workers/pull", worker.Credential, nil, 204, nil)
	if err := f.st.Update(job.ID, func(it *factory.Item) error {
		it.State, it.Question = factory.StateQueued, ""
		it.Stream = &factory.Stream{Log: []factory.LogLine{{Text: "replacement run"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	current := f.pull(t, worker)
	if current.Lease.ID == old.Lease.ID {
		t.Fatal("replacement run must get a new lease")
	}
	before, err := f.st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.st.Revision(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", "/v1/workers/leases/"+old.Lease.ID+"/done", worker.Credential,
		api.WorkerDone{State: api.StateBacklog, Reason: "This machine could not start the old job."}, 409, nil)
	after, err := f.st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("stale completion or its refusal reason changed the replacement run")
	}
	if got, err := f.st.Revision(job.ID); err != nil || got != revision {
		t.Fatalf("stale completion changed revision: got=%d want=%d err=%v", got, revision, err)
	}
}
