# Operations

This guide is for operators running a deployed codeaf organization day to day. By the end, you will know how to pin and upgrade images, back up and restore state, tear down cleanly, read the operator link, inspect logs, and run the offline validation suite.

## Upgrades and image pinning

1. **Pin a commit tag.** `chart/values.yaml` defaults to `tag: dev`, which is mutable. For any deployment you keep, set `tag` to a published **12-character commit tag** (or set full per-image digests under `images`) and keep `pullPolicy: IfNotPresent`. Use `pullPolicy: Always` only when deliberately tracking mutable `dev`.
2. **Apply the upgrade:**
   - Plain Helm:
     ```sh
     helm upgrade codeaf-org deploy/org/kubernetes/chart \
       --namespace codeaf-org \
       -f my-org-values.yaml \
       --set existingSecret=codeaf-org \
       --wait --timeout 15m
     ```
   - Terraform: update `overrides.tag` (or chart files—the `org-release` module hashes `chart/` into `chartRevision` to trigger upgrades on chart edits) and run `terraform apply`.
   - Raw YAML: re-run `helm template` and `kubectl apply -n codeaf-org -f rendered-org.yaml`.
3. **Check rollout status:**
   ```sh
   kubectl -n codeaf-org get pods
   kubectl -n codeaf-org rollout status statefulset/codeaf --timeout=5m
   ```

## Backups and restore

Keeping one replica of each StatefulSet does not substitute for backups.

- **Back up `CODEAF_SERVER_KEY` first.** People's stored provider keys and GitHub access are sealed on disk with `CODEAF_SERVER_KEY`. Losing that key makes stored credentials unreadable even if you still have the `codeaf` PVC. Export the Secret into your organization's password manager or encrypted backup vault (never commit it to git).
- **Back up PVCs consistently while writers are stopped.** Scale the StatefulSets to `0` (or pause writes) before snapshotting the persistent volumes (`codeaf`, `relay`, `agentfield`, `runner`, `swe-af`, `pr-af`, and `sessionhost` if enabled) using your cloud's volume snapshots or Kubernetes backup tool (such as Backup for GKE with `backup_enabled = true` in [Google GKE](google-gke.md)).
- **Restore:** Recreate the namespace and the original Secret (containing the original `CODEAF_SERVER_KEY`), restore the PVCs from snapshots before starting workloads, then install or scale the StatefulSets back up. Note that changing `storageClass` or `persistence.size` in values does not migrate existing PVCs.

## Teardown

Always back up `CODEAF_SERVER_KEY` and PVC data before removing an organization.

- **Plain Helm (`helm uninstall codeaf-org -n codeaf-org`):** Removes workloads, Services, Ingresses, and NetworkPolicies, but **deliberately retains StatefulSet PVCs**, the Secret, and the namespace. Delete them only when you are sure the data is no longer needed:
  ```sh
  kubectl delete namespace codeaf-org
  ```
- **Terraform (`existing-cluster` or `gke/app`):** Running `terraform destroy` **deletes the entire organization** when `manage_namespace = true` (the default): it deletes the namespace, every PVC and its backing cloud disks, and the Terraform-owned Secret holding `CODEAF_SERVER_KEY`.
- For GKE's three-step teardown (including `deletion_protection = false`), see [Google GKE](google-gke.md#gke-teardown). For local k3d teardown, see [Local k3d trial](local.md#local-teardown).

## Operator link

For an unclaimed organization, print the one-time owner link in a private terminal:

```sh
NAMESPACE=codeaf-org ./deploy/org/kubernetes/scripts/operator-link.sh
```

To target a specific kubeconfig and context:

```sh
KUBECONFIG=/path/to/kubeconfig KUBE_CONTEXT=my-context NAMESPACE=codeaf-org \
  ./deploy/org/kubernetes/scripts/operator-link.sh
```

Rules for the operator link:

- **Stdout is a secret.** Do not paste the link into tickets, chat logs, or CI output.
- The helper checks that the link is still `ready` before printing it.
- The link works once and expires after 24 hours. If `codeaf-0` restarts before anyone claims the organization, a fresh link is generated and earlier ones stop working—run the helper again.
- Once the organization is claimed, sign in with an existing account instead; restarting `codeaf-0` does not make a claimed organization claimable again.

## Logs

Inspect pods and logs in the organization namespace:

```sh
kubectl -n codeaf-org get pods
kubectl -n codeaf-org logs statefulset/codeaf --tail=100
kubectl -n codeaf-org logs statefulset/runner --tail=100
kubectl -n codeaf-org logs statefulset/relay --tail=100
kubectl -n codeaf-org logs statefulset/agentfield --tail=100
kubectl -n codeaf-org logs statefulset/swe-af --tail=100
kubectl -n codeaf-org logs statefulset/pr-af --tail=100
```

Avoid sharing raw `codeaf-0` startup logs from an unclaimed organization: they contain the one-time operator link.

## Limits

This Kubernetes recipe deliberately does **not** deploy:

- Object storage or PostgreSQL for AgentField (AgentField uses local SQLite/Bolt).
- `sessionhost` pooling across multiple replicas.
- Automatic cloud-agnostic backups or production high availability / failover.
- Multi-instance `swe-af` without an AgentField control plane that supports node instances.

Cloud-specific behaviour—organization ownership checks against real project ancestry, certificate issuance, cloud CNI enforcement, and billing—cannot be verified by offline checks and must be verified with your cloud credentials.

## Offline checks

Run the offline validation suite from the repository root (no cluster access, no Terraform plan, no cloud calls; provider downloads are the only network access):

```sh
./deploy/org/kubernetes/check.sh
# Or with OpenTofu:
TF=tofu ./deploy/org/kubernetes/check.sh
```

What `check.sh` checks:

- Smoke identity unit tests (`test_smoke.py`).
- Offline script tests (`local_scripts_test.sh`: `local/smoke.sh` exit propagation and `scripts/create-secret.sh` dry-run, key formats, `GITSTUB_TOKEN` derivation, existing-Secret refusal, and no value leaks).
- Helm chart lint and render across `chart/values*.yaml` and every `examples/*/values.yaml`, Compose environment parity (including opt-in profiles), exposure modes, per-service and shared TLS secrets, singleton and `sweAf.multiInstance` refusals, private PVCs and identities, secret references, fencing capabilities, runner placement/profiles, and NetworkPolicy shape (`chart_test.sh` / `tests.py`).
- Terraform formatting (`terraform fmt -check -recursive`) and backend-disabled `init` + `validate` for all four roots (`local`, `gke/cluster`, `gke/app`, `existing-cluster`). Provider versions are pinned with lock hashes for `darwin_arm64`, `linux_amd64`, and `linux_arm64`.

Missing `helm` or `terraform` skips that portion cleanly; Python 3 and PyYAML are required test dependencies. In CI, the `gate-selftest` job in `.github/workflows/org-images.yml` (beside `compose_profiles_test.sh`) is the place to run `deploy/org/kubernetes/check.sh` once Helm, Terraform, and PyYAML are installed; the live k3d smoke test belongs in a separately provisioned integration environment.

## Next

- Review security boundaries in [Security](security.md).
- Diagnose problems in [Troubleshooting](troubleshooting.md).
- Look up chart and Terraform settings in [Configuration](configuration.md).
