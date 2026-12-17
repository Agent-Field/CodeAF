# Continuous integration

## Pull request checks

`PR gate` (`ci.yml`) runs on pull requests into `dev`, `app/v3` and
`santos/dev2`, and pushes to `dev` and `santos/dev2`. The required `check`
status combines the light gate and successful touched-package checks.
Pull requests resolve the merge-base of HEAD and their exact base SHA, so an
`app/v3` PR selects its own changes and attributes failures against its branch
point on `app/v3`, rather than `dev` or unrelated newer base changes.

The light gate builds and vets all Go packages, checks formatting, generates
and tests packed manuals, validates change entries, and runs manual coverage,
structural laws, carried-program help and belt-page checks. Structural laws are
selected through `go/ast` or `go/parser` imports by `scripts/laws.sh`.

`windows native tests` runs the named tests in `.github/windows-native-tests.txt`
on `windows-latest` with Git for Windows, an isolated home and short temp paths.
Every listed test passed natively when it was added. The job is advisory: it is
not part of `check` until it has stayed green.

Touched packages use `scripts/touched-packages.sh` to map the committed diff to
root-module packages using `git diff "$base...HEAD"`, measured from the merge-base.
A base branch advancing after the PR forked therefore does not select other lanes'
packages. CI and local verification use the same selector and pass that merge-base to
the failure classifier. Module changes select the whole tree; changes without Go
or module edits select no package leg. Tests run fresh with `-count=1` in
separate chat, session, command and remaining-package jobs. Heavy packages are
sharded from one compiled test binary, with a 15-minute timeout per shard.

`Kubernetes template` (`kubernetes.yml`) runs `deploy/org/kubernetes/check.sh` on pull requests into `dev` and
`org/main`, and pushes to `dev`, that touch the Kubernetes template or the compose files its tests compare against:
the smoke script's unit test, the local scripts' tests, the chart tests and `terraform validate` of every root.
It needs no cluster or cloud account. It is not part of `check`; run the same script locally before changing the template.

## Local verification

```sh
make test-focus PKGS=./internal/pkg RUN='^TestRegression$$'
make test-quick
make pr-ready
```

Use focused tests during editing. `test-quick` is the light gate. `pr-ready`
adds touched-package tests and, when applicable, tooling acceptance. Commit Go
and module edits first; the selector compares committed history against
`origin/dev`, or `BASE=<commit>`. For an `app/v3` PR, run
`BASE=origin/app/v3 make pr-ready`. Complete heavy suites take a shared per-machine
lock; use focused checks while another full suite is running.

Use `make check` for intentional full-tree validation. It runs the tests,
builds the shipped binary and enforces the size budget described in `PERF.md`.

## Diagnose failures

Read failing job logs before merging. The touched-package classifier uses plain
Go test output, including package results and shard summaries. It retries a
named failure once at the candidate; a repeat failure is probed once at the
exact base. A passing retry is reported as flaky. A failure also present at base
is reported as already failing. Both remain visible as warnings in logs and a
tracking issue; neither is evidence the candidate introduced the failure.

A failure at the candidate with a passing base blocks the check. Build failures,
timeouts, panics, missing results and inconclusive probes stay red. More than
five failed tests in a job stop diagnosis without retries. Fork runs do not
create tracking issues. Local classification makes no issue API calls.

Fix the underlying test or implementation. Do not hide failures with skips,
retry loops or wider timeouts. Use deterministic clocks, scripted providers and
explicit synchronization to reproduce concurrency failures. There is no list
of tests exempted from passing on a clean checkout.

## Full and release checks

`Full check` (`ci-full.yml`) runs nightly and validates promotion candidates.
The nightly run is started by `nightly.yml` on `ci/nightly`, a commit with
exactly dev's tree whose parent is dev's head, so its checks appear on that
commit and not on the pull request that merged last. A red night opens or
updates the issue `ci: the nightly full check is red on dev`.
It runs full tests, cross builds and container-based remote checks; binary size
is reported separately. `Promote to staging` requires a successful fresh Full
check on its exact candidate before moving the pointer. `Release` (`release.yml`)
guards branch ancestry, tests the applicable release surface, builds platform
binaries, and runs the `relay` job before `publish`. The `relay` job hashes the
hosted relay's inputs with `scripts/relay-fingerprint.sh`, skips when the live
Worker's deployment tag already matches, otherwise generates the channel's
Wrangler configuration with `scripts/relay-wrangler-config.sh`, creates the
channel's R2 bucket if needed, deploys the channel's Worker (`caf-fabric-dev` on
`dev`, `caf-fabric-staging` on `staging`, `caf-fabric` on `main` and `stable`
when the repository variable `RELAY_DEPLOY_PRODUCTION` is `true`), proves the
live service with `internal/relay/hosted_test.go` (`CODEAF_RELAY_HOSTED_URL`)
and `codeaf-release service --url`, and rolls back to the recorded prior version
id and stops `publish` if verification fails. Inspect workflow definitions and
live branch rules for current required checks.

CI does not run the race detector. Run `go test -race` on the affected package
when investigating a concurrency issue. A green ordinary test run does not
establish absence of data races. Live-provider tests skip when credentials are
unavailable; container-based remote tests skip without Docker.
