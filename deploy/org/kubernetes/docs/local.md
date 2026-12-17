# Local k3d trial

This guide is for developers and operators who want to try the Kubernetes organization stack locally on a laptop with no cloud account, no provider API keys, and zero model spend. By the end, you will have a single-node k3d cluster running the full stack against the scripted model stub and passing the end-to-end smoke test.

Run every command from the repository root.

## Prerequisites

Install Docker, `k3d`, `kubectl`, `helm`, Terraform 1.6 or newer (or OpenTofu), `python3`, and PyYAML. Allow several GB of Docker disk and RAM. The cluster pulls published images—no local image build or paid credential is needed.

## Start and verify in five commands

```sh
export KUBECONFIG="$PWD/deploy/org/kubernetes/local/.state/kubeconfig"
./deploy/org/kubernetes/local/up.sh
terraform -chdir=deploy/org/kubernetes/terraform/environments/local init
terraform -chdir=deploy/org/kubernetes/terraform/environments/local apply -var="kubeconfig_path=$KUBECONFIG"
./deploy/org/kubernetes/local/smoke.sh
```

How `local/up.sh` behaves:

- If a `codeaf-org` k3d cluster already exists, `up.sh` reuses it. To reuse a different dedicated kubeconfig file, set `KUBECONFIG` to that path in the first command instead.
- All scripts in `local/` target context `k3d-codeaf-org` and **refuse `~/.kube/config`** so your default kubeconfig is never read or modified.
- `up.sh` creates the `codeaf-org` namespace and calls [`scripts/create-secret.sh`](../scripts/create-secret.sh) with empty provider keys to bootstrap the Secret before Terraform installs the release. It never creates or overwrites `deploy/org/.env`, never reads host provider keys, and never rotates an existing Secret.

## Cluster topology and ports

`up.sh` creates exactly one k3d server, zero agents, no load-balancer container, Traefik disabled, `--kubelet-arg=pod-max-pids=1024`, k3s NetworkPolicy enforcement, and `local-path` storage (`values-local.yaml` sets 1 Gi PVCs and 25m / 64 Mi requests, 2 CPU / 768 Mi limits).

Direct host port mappings:

| Service | Host address | NodePort | Pod port |
| --- | --- | --- | --- |
| `codeaf` | `http://localhost:28787` | `30787` | `8787` |
| `relay` | `http://localhost:28788` | `30788` | `8788` |
| `agentfield` | `http://localhost:28080` | `30080` | `8080` |

No host listener uses ports 8787, 8788, or 8080. NodePorts are only for the local trial; password sign-in through a host port still requires HTTPS, so `smoke.sh` signs in over loopback inside `codeaf-0` just like the Compose smoke test. AgentField's admin gRPC port is never exposed.

Note: Docker Desktop LinuxKit kernels lack Landlock, so local k3d runners cannot run real fenced factory steps and `sessionhost` refuses its probe ([Runners and the fence](runners.md)).

## What the smoke test checks

`./deploy/org/kubernetes/local/smoke.sh` runs the checkout's `deploy/org/scripts/smoke.py` inside `runner-0` and `codeaf-0` via `kubectl exec`:

- Runs sections `control`, `org`, `job`, `relay`, replaces every StatefulSet and Deployment pod (`kubectl rollout restart`), then runs `after`, `after-org`, and `relay-after`.
- Verifies the relay volume holds a device directory database and zero chat blobs.
- Prints `PASS` or `FAIL` per section, exits nonzero on failure, and leaves the stack running.
- Consumes the first operator link and creates throwaway `owner` / `Priya` test accounts with a random password stored only in the `codeaf` PVC.

Run `smoke.sh` only on an unclaimed trial organization; it is an acceptance test, not a production health monitor and not idempotent against an already claimed organization.

## Reading the operator link locally

For an unclaimed local trial (before running `smoke.sh`), print the one-time operator link in a private terminal:

```sh
export KUBECONFIG="$PWD/deploy/org/kubernetes/local/.state/kubeconfig"
KUBE_CONTEXT=k3d-codeaf-org ./deploy/org/kubernetes/scripts/operator-link.sh
```

After `smoke.sh` has claimed the organization, sign in with an existing account instead—restarting `codeaf-0` does not make a claimed organization claimable again. See [Operations](operations.md#operator-link).

## Local teardown

1. To remove only the Kubernetes release while keeping PVCs, the Secret, and the namespace:
   ```sh
   terraform -chdir=deploy/org/kubernetes/terraform/environments/local destroy -var="kubeconfig_path=$KUBECONFIG"
   ```
   Helm uninstall deliberately retains StatefulSet PVCs; the locally bootstrapped Secret and namespace remain too. Delete them only when their data is no longer needed.
2. To delete **only** the k3d cluster named `codeaf-org` and all its `local-path` volumes:
   ```sh
   ./deploy/org/kubernetes/local/down.sh --delete-cluster
   ```
   Nothing automatically tears down the local trial cluster. `local-path` data survives pod replacement, not cluster deletion.

## Next

- Ready for a real cluster? Start with [Requirements](requirements.md) and [Install on any cluster](install.md).
- Inspect the offline validation suite in [Operations](operations.md#offline-checks).
