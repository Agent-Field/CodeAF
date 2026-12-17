# Security, singletons and process limits

This document is for security reviewers and platform engineers evaluating how the codeaf Kubernetes chart isolates workloads, handles credentials, restricts network traffic, and bounds processes. By the end, you will understand every security boundary enforced by the chart and what your cluster must enforce itself.

## Singleton boundaries

`codeaf`, `agentfield`, `relay`, `sessionhost`, and `pr-af` are single-replica StatefulSets with separate PVCs:

- `codeaf`'s budget admission and active registries are process-local.
- `agentfield` uses local SQLite and Bolt storage.
- `relay` keeps a local device directory.
- `sessionhost` holds one endpoint and active user/process state.
- `pr-af` callbacks are not instance-aware.

The chart fails rendering rather than allowing unsafe replicas above `1` on those five services. `swe-af` and `runner` are also StatefulSets so every ordinal gets a private home or workspace PVC; `runner`'s `CODEAF_FACTORY_NODE_ID` comes from `metadata.name`, so no runner shares another's home. Multiple `swe-af` replicas require explicit `sweAf.multiInstance: true` and an AgentField control plane with node-instance support.

## Container users, seccomp and service accounts

- **Startup UID drop:** Published entrypoints briefly start as root to own freshly mounted volumes, then drop to uid `10001` (`codeaf`, `relay`, `runner`), `65532` (`agentfield`), `10002` (`swe-af`), or `10003` (`pr-af`). This preserves the images' startup contract; a Kubernetes **Restricted** Pod Security namespace will reject these root-starting images.
- **No privilege escalation or service-account tokens:** Every container sets `allowPrivilegeEscalation: false`, and every pod sets `automountServiceAccountToken: false`.
- **Seccomp and AppArmor:** Every container runs with `seccompProfile: {type: RuntimeDefault}` except `runner`, which may opt into `Unconfined` or a `Localhost` profile (along with `appArmorProfile`) so its factory-step fence can create user namespaces and mounts ([Runners and the fence](runners.md)). The chart refuses `seccompProfile` or `appArmorProfile` overrides on any other service.
- **No privileged pods:** There are no privileged containers, no host networking, no host filesystem mounts, and no fencing bypasses.

## Hosted chats and `sessionhost`

`sessionhost` is **off by default** (`sessionhost.enabled: false`). When enabled:

- It stays root with `cap_drop: [ALL]` and **only five capabilities**: `SETUID`, `SETGID`, `CHOWN`, `KILL`, `SETPCAP`, plus `CODEAF_SESSIONHOST_REQUIRE=uid+fence`.
- It receives only `CODEAF_HOSTED_SECRET` (no model provider keys, no AgentField key, no GitHub token).
- After enabling it, verify the node supports both UID switching and Landlock ABI 6 (Linux 6.12 or newer):
  ```sh
  kubectl -n codeaf-org exec sessionhost-0 -- codeaf sessionhost probe
  ```
- If UID switching or Landlock is unavailable under your kernel, runtime, or security policy, keep hosted chats disabled—never weaken `CODEAF_SESSIONHOST_REQUIRE` to get a green health check. Docker Desktop LinuxKit kernels without Landlock (including `6.12.54-linuxkit`) refuse the probe even when UID switching and all five capabilities are present.

## NetworkPolicies

The chart creates one `NetworkPolicy` per workload when `networkPolicy.enabled: true` (the default). **Policies require an enforcing CNI**; Helm cannot enforce them on its own ([Requirements](requirements.md#1-a-kubernetes-cluster)).

What the policies allow:

- **Directed service traffic:** Only the edges declared in `chart/templates/networkpolicies.yaml` (replies are permitted by connection tracking). Exposed services (`codeaf`, `relay`, and optionally `agentfield`) allow ingress on their service port only when `expose.<service>.enabled` is true and `expose.type` is not `none`.
- **DNS on port 53 (UDP and TCP) to any resolver:** Deliberately destination-free so clusters using kube-dns/CoreDNS pods, node-local DNS caches (such as GKE's default NodeLocal DNSCache, which answers on the node rather than a kube-dns pod), or link-local cloud resolvers keep working.
  - **Trade-off:** Services with no internet egress rule (`relay`, `agentfield`, `modelstub`, `gitstub`, and `runner` when `networkPolicy.runnerInternet: false`) can still send DNS queries to an external resolver, which compromised code could use as a covert channel. Where your cluster's resolver IP addresses are known and fixed, narrow DNS egress in a policy of your own.
- **Internet egress for `codeaf`, `swe-af`, `pr-af`, and `sessionhost`:** IPv4 `0.0.0.0/0` on TCP `443`, `80`, `22`, and `9418`, **excluding** RFC1918 (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), link-local (`169.254.0.0/16`, including cloud metadata endpoints), CGNAT (`100.64.0.0/10`), and any `networkPolicy.extraPrivateCidrs`. `sessionhost` can reach only `codeaf:8787` inside the cluster—never `agentfield` or another service.
- **Mail egress for `codeaf` (`networkPolicy.smtpPorts`, default `[587, 465]`):** IPv4 `0.0.0.0/0` on the listed TCP ports, with the same private-range exclusions, so invitation mail can reach an SMTP server. `[]` removes the rule.
- **Runner internet egress (`networkPolicy.runnerInternet: true` by default):** Allows `runner` IPv4 egress on TCP `443` and `80` (with the same private-range exclusions) so factory jobs can fetch packages (Go modules, npm, PyPI, crates) and run tests on a fresh checkout.
  - Because Kubernetes `NetworkPolicy` cannot filter by domain name, domain allowlists and egress logs belong one layer down in your cloud firewall for the runner node pool (for example, on GKE, a Cloud NGFW firewall policy with FQDN objects and firewall rules logging targeted at the runner pool's nodes; on AWS or Azure, an egress firewall or proxy).
  - Set `networkPolicy.runnerInternet: false` to seal runners to DNS, `codeaf`, and `agentfield`.
- **IPv6:** No IPv6 internet egress is allowed by this IPv4 recipe.

## Process limits (PIDs)

Kubernetes PID limits are **pod-level kubelet settings**, not container resource fields, and threads count toward the limit:

- Local k3d (`local/up.sh`) sets `--kubelet-arg=pod-max-pids=1024`.
- GKE (`gke/cluster`) sets `kubelet_config.pod_pids_limit = 4096` (default; GKE's supported range is `1024–4194304`).

A container's own `pids.max` may report `max` while its parent pod cgroup enforces the kubelet limit. On local k3d, you can inspect the parent pod cgroup directly on the node:

```sh
pod_uid=$(kubectl -n codeaf-org get pod swe-af-0 -o jsonpath='{.metadata.uid}')
docker exec k3d-codeaf-org-server-0 cat "/sys/fs/cgroup/kubepods/burstable/pod${pod_uid}/pids.max"
```

## Next

- Configure runner isolation in [Runners and the fence](runners.md).
- Check all chart security switches in [Configuration](configuration.md).
- Diagnose policy or fencing failures in [Troubleshooting](troubleshooting.md).
