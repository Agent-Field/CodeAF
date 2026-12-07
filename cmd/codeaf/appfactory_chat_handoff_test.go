package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestFactoryChatHandoffKeepsContextAndAssignee(t *testing.T) {
	world := newLocalSetup(t)
	status := world.start()
	repo := diffRepo(t)
	if err := world.backend.local.host.floor.SetRepos([]string{"acme/example"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "handoff-chat")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := filepath.Base(dir)
	transcript := filepath.Join(dir, "transcript.jsonl")
	const recorded = `{"type":"message","role":"user","content":"Fix the delivery retry"}
{"type":"message","role":"assistant","content":"The failed jobs need exponential backoff."}
{"type":"message","role":"tool","toolCallId":"call-1","content":"internal result"}
`
	if err := os.WriteFile(transcript, []byte(recorded), 0600); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveMeta(dir, session.Meta{ID: id, Title: "Delivery retry", Workspace: repo}); err != nil {
		t.Fatal(err)
	}
	agent := world.backend.agent(id)
	world.backend.locked(func() {
		agent.transcript = transcript
		agent.view.Workspace = repo
	})
	var result appwire.FactoryJobActed
	world.must("factory.chat_handoff", map[string]any{
		"agent": id, "factory": status.Factory, "repo": "acme/example",
		"title": "Finish delivery retry", "assignee": "alice",
	}, &result)
	job, err := world.backend.local.host.floor.Get(result.Job)
	if err != nil || job.Assignee != "alice" || job.Ask == nil || job.Ask.FromRef == nil || job.Ask.FromRef.ID != id ||
		!strings.Contains(job.Ask.Text, "Fix the delivery retry") ||
		!strings.Contains(job.Ask.Text, "need exponential backoff") || strings.Contains(job.Ask.Text, "internal result") {
		t.Fatalf("handoff job = %+v, %v", job, err)
	}
}

func TestFactoryChatHandoffReplaysAfterTheSourceChatChanges(t *testing.T) {
	const client = "6713e10a-fb0b-443e-b9b1-2b3f15cb4c53"
	var posted atomic.Int64
	stub := startStub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/features":
			_, _ = io.WriteString(w, `{"features":["job_create_status","factory.chat_handoff.start_now"]}`)
		case "/v1/jobs":
			if r.Header.Get(api.JobCreateClientIDHeader) != client || posted.Add(1) != 1 {
				http.Error(w, "unexpected create", http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"factory":{"name":"Stub"},"id":9,"client_id":"`+client+`"}`)
		case "/v1/jobs/create-status":
			if r.URL.Query().Get("client_id") != client || posted.Load() != 1 {
				http.Error(w, "unexpected lookup", http.StatusUnprocessableEntity)
				return
			}
			_, _ = io.WriteString(w, `{"factory":{"name":"Stub"},"state":"created","job":9,"client_id":"`+client+`"}`)
		default:
			http.NotFound(w, r)
		}
	})
	b, attached := attachStub(t, testFactoryHub(t), stub, "stub-token")
	w := wireOver(t, b)
	dir := filepath.Join(t.TempDir(), "handoff-retry-chat")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	chat := filepath.Base(dir)
	transcript := filepath.Join(dir, "transcript.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"message","role":"user","content":"Retain these words"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveMeta(dir, session.Meta{ID: chat, Title: "Saved chat", Workspace: dir}); err != nil {
		t.Fatal(err)
	}
	a := b.agent(chat)
	b.locked(func() { a.transcript, a.view.Workspace = transcript, dir })
	params := map[string]any{
		"agent": chat, "factory": attached.ID, "repo": "acme/api", "title": "Handoff",
		"assignee": "sam", "start": "now", "quote_id": "test-quote", "client_id": client,
	}
	first, code, msg := w.call("factory.chat_handoff", params)
	if code != "" || posted.Load() != 1 {
		t.Fatalf("first handoff = %s, %s %s", first, code, msg)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"message","role":"user","content":"A new message"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, code, msg := w.call("factory.chat_handoff", params)
	if code != "" || string(again) != string(first) || posted.Load() != 1 {
		t.Fatalf("replay = %s, %s %s, creates = %d", again, code, msg, posted.Load())
	}
	params["title"] = "Conflicting"
	if _, code, _ := w.call("factory.chat_handoff", params); code != appwire.CodeConflict {
		t.Fatalf("conflicting handoff = %s", code)
	}
}
