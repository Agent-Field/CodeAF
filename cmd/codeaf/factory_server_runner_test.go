package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func withServerRunnerEnv(t *testing.T, values map[string]string) {
	t.Helper()
	previous := serverRunnerEnv
	serverRunnerEnv = func(k string) string { return values[k] }
	t.Cleanup(func() { serverRunnerEnv = previous })
}

// THE STACK'S RUNNER JOINS ITS ORGANIZATION SERVER as the server runner when
// the operator's .env names the server: its factory is a target beside any
// other, reached with the runner's service access and no person's sign-in.
func TestTheStacksRunnerJoinsItsOrganizationServerAsTheServerRunner(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &appFactoryHost{floor: st, credentials: newFactorySessions()}
	withServerRunnerEnv(t, map[string]string{"CODEAF_ORG_RUNNER_URL": "http://codeaf:8787/", "CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_runner"})
	got := h.targets()
	if len(got) != 1 || got[0].url != "http://codeaf:8787" || got[0].token != "cfs_runner" || !serverRunnerTarget(got[0]) {
		t.Fatalf("targets = %+v", got)
	}
	attach := serverRunnerWorker(got[0], factoryAttachShape{handle: "someone", takes: map[string]bool{"*": true}})
	if attach.handle != factory.ServerRunnerHandle || len(attach.takes) != 0 {
		t.Fatalf("the server runner attaches as %+v", attach)
	}

	// The runner's own local factory stays a target beside the server.
	h.defaultTarget = func() (factoryTarget, error) { return factoryTarget{url: "http://127.0.0.1:4100"}, nil }
	if got := h.targets(); len(got) != 2 || got[0].url != "http://127.0.0.1:4100" || got[1].url != "http://codeaf:8787" {
		t.Fatalf("with a local factory, targets = %+v", got)
	}
	h.defaultTarget = nil

	withServerRunnerEnv(t, map[string]string{"CODEAF_ORG_RUNNER_URL": "http://codeaf:8787"})
	if got := h.targets(); len(got) != 0 {
		t.Fatalf("with no service access the runner joins %+v", got)
	}
}
