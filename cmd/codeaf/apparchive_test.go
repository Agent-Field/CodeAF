package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
)

func TestOrderArchivePreflightReportsCurrentRunsAndRequiresRevision(t *testing.T) {
	b, _, store := ordersBackend(t)
	order := proposedOrder(t, store)
	if _, err := store.Ratify(order.ID); err != nil {
		t.Fatal(err)
	}
	run, err := store.QueueNow(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.OrderArchivePreflight(order.ID)
	if err != nil || len(p.QueuedRuns) != 1 || p.QueuedRuns[0].ID != run.ID {
		t.Fatalf("preflight = %+v, %v", p, err)
	}
	if _, err := b.ArchiveOrder(order.ID, p.Rev-1); err == nil {
		t.Fatal("archived at a stale revision")
	}
	view, err := b.ArchiveOrder(order.ID, p.Rev)
	if err != nil || view.State != appwire.OrderStopped || view.ArchivedAt == nil {
		t.Fatalf("archive = %+v, %v", view, err)
	}
	p, err = b.OrderArchivePreflight(order.ID)
	if err != nil || len(p.QueuedRuns) != 0 {
		t.Fatalf("after archive = %+v, %v", p, err)
	}
	if historical, err := store.Run(run.ID); err != nil || historical.Outcome != automation.OutcomeSkipped {
		t.Fatalf("run history = %+v, %v", historical, err)
	}
	if _, err := store.QueueNow(order.ID); err == nil {
		t.Fatal("archived order accepted a new run")
	}
}

func TestAgentArchiveRefusesWhileAnOwnedTaskNeedsAttention(t *testing.T) {
	root := resolvedTempDir(t)
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, filepath.Join(root, "profile"))
	transcript, err := appMint(root)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := `{"type":"tasks","version":1,"seq":1,"nodes":[{"id":1,"title":"review the result","brief":"review","acceptance":"reviewed","state":"unverified"}]}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(transcript), "tasks.json"), []byte(checkpoint), 0600); err != nil {
		t.Fatal(err)
	}
	b := newAppBackend(newAppRecorder(), nil)
	defer b.Close()
	id := appAgentID(transcript)
	p, err := b.AgentArchivePreflight(id)
	if err != nil || len(p.OwnedTasks) != 1 || p.OwnedTasks[0].ID != id+":1" {
		t.Fatalf("preflight = %+v, %v", p, err)
	}
	if err := b.Archive([]string{id}); err == nil || b.tidied(id) {
		t.Fatalf("archive changed an agent with a task needing attention: %v", err)
	}
}

func TestOrderArchiveRequestsStopForRunningWork(t *testing.T) {
	b, _, store := ordersBackend(t)
	order := proposedOrder(t, store)
	if _, err := store.Ratify(order.ID); err != nil {
		t.Fatal(err)
	}
	run, err := store.QueueNow(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Start(run.ID); err != nil {
		t.Fatal(err)
	}
	p, err := b.OrderArchivePreflight(order.ID)
	if err != nil || len(p.RunningRuns) != 1 || p.RunningRuns[0].ID != run.ID {
		t.Fatalf("preflight = %+v, %v", p, err)
	}
	if _, err := b.ArchiveOrder(order.ID, p.Rev); err != nil {
		t.Fatal(err)
	}
	stops, err := store.StopRequested()
	if err != nil || !stops[run.ID] {
		t.Fatalf("stop requests = %+v, %v", stops, err)
	}
}
