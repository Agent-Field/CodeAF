---
kind: fixed
title: A factory pull request names paths relative to the repository
pr: 3161
surface: [factory]
---

A factory pull request's "Passed locally" commands, summary lines and claims
spelled every path from the runner's work folder, so a reader saw
`cd /data/codeaf/v3/factory/work/agentfield-1184/sdk/go && go test ./...` and
could not tell what in the repository had run. Those paths are now relative to
the repository: `cd sdk/go && go test ./...`, `sdk/go/ai/x_test.go`, and a
command run at the root reads `make test`. A path outside the job's folder is
kept as it was.
An unresolved check the owner accepted keeps the repository folder it ran in
(`go test ./... (in examples/go_agent_nodes)`), so it no longer reads as the
whole suite next to a passing `go test ./...`.
