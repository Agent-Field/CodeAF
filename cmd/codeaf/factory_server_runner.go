package main

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── THIS STACK'S RUNNER AS ITS ORGANIZATION'S SERVER RUNNER ────────────────
//
// In an organization, Factory runs on the organization's server. The stack's
// runner (deploy/org, the `runner` service) is told its server's address in
// CODEAF_ORG_RUNNER_URL and joins it as the organization's server runner:
// it registers with the runner's own service access
// (CODEAF_FACTORY_RUNNER_MODEL_TOKEN, which ./setup.sh made), never with a
// person's sign-in, attaches under the service identity
// [factory.ServerRunnerHandle], and leases any member's job there. Each job
// still runs as the member who started it: its model calls through the
// model door with the job's own access, its git through the job's git door
// with that member's GitHub access.

// serverRunnerEnv reads the runner's settings; tests replace it.
var serverRunnerEnv = env.Get

// serverRunnerTargetNow is the organization server this runner joins as its
// server runner, false when the operator named none or the runner holds no
// service access.
func serverRunnerTargetNow() (factoryTarget, bool) {
	base := strings.TrimRight(strings.TrimSpace(serverRunnerEnv("CODEAF_ORG_RUNNER_URL")), "/")
	token := strings.TrimSpace(serverRunnerEnv("CODEAF_FACTORY_RUNNER_MODEL_TOKEN"))
	if base == "" || token == "" {
		return factoryTarget{}, false
	}
	return factoryTarget{url: base, token: token}, true
}

// serverRunnerTarget is whether target is the organization server this runner
// serves as its server runner.
func serverRunnerTarget(target factoryTarget) bool {
	server, ok := serverRunnerTargetNow()
	return ok && server.url == strings.TrimRight(target.url, "/") && server.token == target.token
}

// factoryAttachShape is who a runner says it is when it attaches: its handle
// and the unassigned work it offers to take.
type factoryAttachShape struct {
	handle string
	takes  map[string]bool
}

// serverRunnerWorker is how the server runner attaches to target: under its
// service identity, offering no unassigned work (a job runs as its member,
// and unassigned work has none). Any other target keeps shape.
func serverRunnerWorker(target factoryTarget, shape factoryAttachShape) factoryAttachShape {
	if !serverRunnerTarget(target) {
		return shape
	}
	return factoryAttachShape{handle: factory.ServerRunnerHandle, takes: map[string]bool{}}
}
