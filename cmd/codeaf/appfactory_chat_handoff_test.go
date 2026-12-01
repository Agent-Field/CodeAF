package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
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
