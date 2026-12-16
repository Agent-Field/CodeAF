# Troubleshooting

This page is for operators diagnosing common setup and runtime failures on Kubernetes. Each entry states the symptom, the cause, the fix, and where to read more.

## Factory step refused: "This computer cannot keep this run's commands out of the factory's own records"

- **Cause:** `runner-0` is scheduled on a node whose kernel lacks active Landlock, or its container still runs with `RuntimeDefault` seccomp (which blocks unprivileged user namespaces).
- **Fix:** Move runners onto a dedicated node pool running a supported Linux kernel with Landlock active, set `runner.seccompProfile: {type: Unconfined}` (or a matching `Localhost` profile) and `runner.appArmorProfile: {type: Unconfined}`, recreate `runner-0`, and confirm `"fence_mode": "full"` with the probe.
- **More:** [Runners and the fence](runners.md).

## Commands fail with "jail: permission denied" (exit 126)

- **Cause:** The node's runtime-default AppArmor profile (such as Ubuntu's `cri-containerd.apparmor.d`) denies the mounts that the runner's fence makes inside its user namespace.
- **Fix:** Set `runner.appArmorProfile: {type: Unconfined}` (or a `Localhost` profile that permits the fence's mounts), keep runners isolated on their own node pool, recreate `runner-0`, and re-run the runner probe.
- **More:** [Runners and the fence](runners.md).

## Runner probe prints `mount_error` with `EACCES`

- **Cause:** Either `runner.seccompProfile` / `runner.appArmorProfile` is still blocking namespaces or mounts, or you are on a stock Ubuntu 24.04 node image where `kernel.apparmor_restrict_unprivileged_userns=1` moves unconfined user-namespace processes into a mount-denying AppArmor profile.
- **Fix:** Confirm both runner profiles are set in values and applied to the pod (`kubectl -n codeaf-org get pod runner-0 -o yaml`). On Ubuntu 24.04 nodes outside GKE, check `sysctl kernel.apparmor_restrict_unprivileged_userns` on the runner node; if it is `1`, set `kernel.apparmor_restrict_unprivileged_userns=0` on runner nodes only (via launch template user data or a runner-only DaemonSet), recreate `runner-0`, and re-run the probe.
- **More:** [Runners and the fence — Ubuntu 24.04 AppArmor note](runners.md#ubuntu-2404-apparmor-note).

## `runner-0` stays `Pending`

- **Cause:** No node in the cluster matches `runner.nodeSelector` and `runner.tolerations` (by default `codeaf.dev/pool=runner` and `codeaf.dev/pool=runner:NoSchedule`), or no runner node has enough free CPU/memory.
- **Fix:** Run `kubectl describe pod -n codeaf-org runner-0` to read the scheduling event. Label and taint your dedicated runner node pool (`codeaf.dev/pool=runner` and `codeaf.dev/pool=runner:NoSchedule`), or update `runner.nodeSelector` and `runner.tolerations` in your values file to match your runner pool.
- **More:** [Runners and the fence](runners.md#isolate-runners-on-their-own-node-pool) and [Install on any cluster — Step 4](install.md#4-install-the-chart).

## A certificate never becomes ready

- **Cause:** One of three common issues:
  1. DNS `A` or `CNAME` records do not yet point at the Ingress address.
  2. Cloudflare proxying (orange cloud) is turned on, blocking HTTP-01 validation or Google ManagedCertificate checks.
  3. On cert-manager, both the `codeaf` and `relay` Ingresses share the same `tls.secretName` (cert-manager refuses to update a Certificate owned by another Ingress, leaving the second hostname uncovered).
- **Fix:** Confirm DNS resolves to your Ingress address (`dig +short org.example.com`), set Cloudflare records to **DNS only** (grey cloud), and when using cert-manager give each Ingress its own `expose.codeaf.tlsSecret` and `expose.relay.tlsSecret`. Inspect certificate events with `kubectl describe certificate -n codeaf-org` (or `kubectl describe managedcertificate -n codeaf-org` on GKE).
- **More:** [Install on any cluster — Step 5](install.md#5-configure-dns-and-verify-https) and [Configuration](configuration.md#chart-values).

## Pods cannot resolve names after enabling NetworkPolicies

- **Cause:** Custom cluster NetworkPolicies or a strict CNI enforcement mode (such as EKS VPC CNI `NETWORK_POLICY_ENFORCING_MODE=strict` without a policy for CoreDNS) are blocking DNS traffic. By default, this chart's NetworkPolicies intentionally allow UDP and TCP port 53 to any destination so node-local DNS caches (such as GKE's default NodeLocal DNSCache) and link-local cloud resolvers keep working.
- **Fix:** Check `kubectl -n codeaf-org get networkpolicy` to verify the chart's port 53 egress rule is intact, confirm CoreDNS / kube-dns pods are healthy and allowed by any cluster-wide policies, and verify your CNI is not dropping node-local DNS traffic.
- **More:** [Security — NetworkPolicies](security.md#networkpolicies).

## The operator link stopped working

- **Cause:** The one-time owner link was already used to claim the organization, expired after 24 hours, or `codeaf-0` restarted before the organization was claimed (each restart before claim replaces the link).
- **Fix:** If nobody has claimed the organization yet, run `NAMESPACE=codeaf-org ./deploy/org/kubernetes/scripts/operator-link.sh` again to read the current link (if it expired after 24 hours, restart `statefulset/codeaf` first to generate a fresh link). If the organization is already claimed, sign in with an existing account instead.
- **More:** [Operations — Operator link](operations.md#operator-link).

## Connections drop after about a minute

- **Cause:** Your Ingress controller or an upstream cloud load balancer is closing quiet connections, slow uploads, or streaming requests at its default 60-second timeout (for example AWS ALB's `idle_timeout.timeout_seconds` default of 60s, Azure Application Gateway for Containers' strict 60s request timeout, or Traefik's `readTimeout` default of 60s on quiet connections).
- **Fix:** Raise the proxy timeout to 3600s and check any load balancer sitting in front of your Ingress controller separately:
  - **Traefik:** Apply [`examples/any-cluster/traefik-values.yaml`](../examples/any-cluster/traefik-values.yaml) (`readTimeout=3600s` and `idleTimeout=3600s` on `websecure`).
  - **AWS ALB:** Set `alb.ingress.kubernetes.io/load-balancer-attributes: idle_timeout.timeout_seconds=3600` identically on all Ingresses in the group (see [`examples/aws-eks/values.yaml`](../examples/aws-eks/values.yaml)).
  - **Azure AKS:** Use Traefik instead of Application Gateway for Containers ([Azure AKS](azure-aks.md#4-exposure-use-traefik-and-cert-manager)).
- **More:** [Install on any cluster — Step 1](install.md#1-prepare-the-cluster) and [Amazon EKS](aws-eks.md#4-install-codeaf-with-the-eks-values).

## Password sign-in refused ("Passwords are only sent to this server over https")

- **Cause:** `codeaf.trustedProxies` is empty or does not match the source IP range of the Ingress controller or load balancer forwarding `X-Forwarded-Proto: https`, or you connected over plain HTTP (such as a local NodePort).
- **Fix:** Set `codeaf.trustedProxies` to the CIDR of your Ingress pods or load balancer (and `relay.env.CODEAF_RELAY_TRUST_PROXY: 'on'`), apply the change, and confirm `curl -fsS https://org.example.com/v1/about` reports `"scheme": "https"`.
- **More:** [Install on any cluster — Step 5](install.md#5-configure-dns-and-verify-https).

## Chart fails to render (`singleton`, `multiInstance`, or `existingSecret` error)

- **Cause:** The chart enforces safety checks at template time: setting `replicas > 1` on a singleton (`codeaf`, `agentfield`, `relay`, `sessionhost`, `prAf`), setting `sweAf.replicas > 1` without `sweAf.multiInstance: true`, putting a secret-named variable in `<service>.env`, or setting `seccompProfile`/`appArmorProfile` on a service other than `runner`.
- **Fix:** Keep singleton services at `1` replica, move secret keys into the Kubernetes Secret (`existingSecret`), and apply `seccompProfile`/`appArmorProfile` only under `runner`.
- **More:** [Configuration](configuration.md) and [Security](security.md).

## Next

- Check cluster prerequisites in [Requirements](requirements.md).
- Inspect pod logs in [Operations](operations.md#logs).
- Return to the [Kubernetes overview](../README.md).
