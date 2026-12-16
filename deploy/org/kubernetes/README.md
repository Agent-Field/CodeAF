# A codeaf organization on Kubernetes

One Helm chart runs the published multi-architecture organization images in separate pods.
Terraform installs it on an existing cluster, or creates a guarded GKE cluster first.
[Compose](../compose.yaml) owns the service contract; the [operator guide](../README.md)
explains accounts, spend, HTTPS, backups and the relay. This recipe preserves local disk
state and singleton boundaries; it does not turn the application into a highly available service.

## What it deploys and what you need

One release in its own namespace (`codeaf-org` by default) runs these pods. The
[operator guide](../README.md#what-it-runs) describes each one.

- `codeaf`: the organization server. People join it from the WorkAF desktop app.
- `relay`: the organization's relay, so members' computers can pair and open each other's chats.
- `agentfield`: the AgentField control plane that routes factory work.
- `runner-0`: the factory runner, where a job's steps run. Raise `runner.replicas` for more runners.
- `swe-af` and `pr-af`: the reasoner nodes that build an issue into a pull request and review it.
- `sessionhost` for hosted chats: off by default ([below](#chart-values)). It needs nodes with Landlock ABI 6
  (Linux 6.12 or newer, Landlock enabled), which GKE's current node images do not offer. While it is off, members'
  chats run on their own computers; factory jobs still run on the cluster's runners.

You need:

- **A cluster.** It must enforce NetworkPolicies and provide ReadWriteOnce volumes. GKE is created for you
  below; on EKS, AKS or another cluster, bring your own.
- **Runner nodes whose kernel has Landlock**, with user namespaces and mounts allowed. Without them every
  factory step is refused. The GKE steps below create such a pool; see [Runners and the fence](#runners-and-the-fence).
- **Two DNS names**, one for the organization and one for its relay.
- **A model key** (`OPENROUTER_API_KEY`) for factory jobs.
- **GitHub access:** a GitHub App for sign-in and repositories ([step 5](#your-own-organization-on-gke-step-by-step)),
  and a `GH_TOKEN` that can read your private repositories, for PR-AF's reviews.
- **Tools:** Terraform 1.6 or newer (or OpenTofu), kubectl and Helm, plus your cloud's CLI.

A team of a few people runs comfortably on the GKE defaults (one autoscaling e2-standard-4 pool, 1 to 3 nodes) plus
the runner pool step 3 turns on (e2-standard-4, 1 to 2 nodes). See [GCP costs](#gcp-costs-and-guardrails).

## Your own organization on GKE, step by step

The short path from an empty Google Cloud project to signing in as the owner. Each step links to the
detail further down. You need gcloud, Terraform >= 1.6 (or OpenTofu), kubectl and Helm, and a project
with billing that sits directly under your company's Google Cloud organization. A personal project is
refused, and for now so is a project inside a folder. Run every command from the repository root.

1. **Sign in and choose the project.** Note the organization ID it prints; the guardrail refuses every other.

   ```sh
   gcloud auth login && gcloud auth application-default login
   gcloud config set project PROJECT && gcloud auth application-default set-quota-project PROJECT
   gcloud services enable compute.googleapis.com container.googleapis.com iam.googleapis.com \
     cloudresourcemanager.googleapis.com gkebackup.googleapis.com
   gcloud projects describe PROJECT --format='value(parent.type,parent.id)'   # organization 123456789012
   ```

   Budget alerts (`billing_account_id`) also need `billingbudgets.googleapis.com`.

2. **Make a private bucket for Terraform state.** State holds the generated secrets.

   ```sh
   gcloud storage buckets create gs://PROJECT-codeaf-tfstate --location=REGION \
     --uniform-bucket-level-access --public-access-prevention
   gcloud storage buckets update gs://PROJECT-codeaf-tfstate --versioning
   ```

   In `terraform/environments/gke/cluster` and `terraform/environments/gke/app`, copy `backend.tf.example`
   to `backend.tf` and set that bucket, with a different `prefix` for each.

3. **Create the cluster.**
   - Copy `terraform.tfvars.example` to `terraform.tfvars` in `gke/cluster`.
   - Set `project_id`, `allowed_organization_id`, `zone` and `owner`.
   - Set `runner_pool = { enabled = true }`. It adds an Ubuntu node pool only the factory runners use, because
     GKE's default node image has no Landlock and a runner there refuses every factory step.
   - Optional: `machine_type`, `max_nodes`, and `backup_enabled = true` for daily backups.
   - If your role is Editor rather than Owner, also set `manage_node_iam = false`.

   ```sh
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster init
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster apply
   ```

   It prints `ingress_ips` (two fixed addresses), `ingress_ip_names` and `runner_placement`. With `manage_node_iam = false` it
   also prints `node_iam_grant_command`; a project Owner runs that once so the nodes can write logs and metrics.

4. **Give the two addresses names.**
   - Add an A record for each hostname at your DNS provider, pointing at its `ingress_ips` address. On
     Cloudflare, use "DNS only" (grey cloud); a proxied record stops Google issuing the certificate.
   - No access to DNS yet? `org.203-0-113-10.sslip.io` resolves to `203.0.113.10` with no setup (put
     your own address, dashes for dots). Moving to your own domain later means everyone reconnects once.

5. **Install the organization.**
   - Copy the example tfvars in `gke/app`.
   - Set `cluster_name` and `zone` to match step 3, `public_url` and `relay_url` to the two names, and
     `static_ip_names` to the `ingress_ip_names` output.
   - Put the runners on the runner pool: `overrides.runner` is the `runner_placement` output
     ([Runners and the fence](#runners-and-the-fence) explains the two `Unconfined` profiles).
   - Choose a GitHub App ([operator guide](../README.md#github-app)) and set it in the same `overrides`:
     - **Your own App**, the usual choice for a company. Create it as described in
       [Advanced setup with your own GitHub App](../README.md#advanced-setup-with-your-own-github-app), install
       it on your GitHub organization with the repositories the organization may use, and set its App ID and
       client ID. Its private key is a secret: it goes in the key map below.
     - **The shared Agent-Field App**, when Agent-Field has given you its client ID, URL slug and display name.
       Set those three instead (the slug is what turns on shared App mode), and leave out the App ID and private
       key. A GitHub organization owner installs it and chooses repositories.

   ```hcl
   overrides = {
     runner = {
       nodeSelector    = { "codeaf.dev/pool" = "runner" }
       tolerations     = [{ key = "codeaf.dev/pool", operator = "Equal", value = "runner", effect = "NoSchedule" }]
       seccompProfile  = { type = "Unconfined" }
       appArmorProfile = { type = "Unconfined" }
     }
     codeaf = { env = {
       CODEAF_GITHUB_APP_ID    = "1234567"      # your own App
       CODEAF_GITHUB_CLIENT_ID = "Iv23li..."
       # Shared Agent-Field App instead: CODEAF_GITHUB_CLIENT_ID, CODEAF_GITHUB_APP_SLUG, CODEAF_GITHUB_APP_NAME
     } }
   }
   ```

   - Pass the keys without writing them to a file or your shell history: the model key, a `GH_TOKEN` that lets
     PR-AF clone your private repositories, and your own App's private key (leave that one out with the shared App).
     Then apply.

   ```sh
   read -rs KEY && read -rs GHT && export TF_VAR_provider_keys="{OPENROUTER_API_KEY=\"$KEY\", GH_TOKEN=\"$GHT\", CODEAF_GITHUB_APP_PRIVATE_KEY=\"$(awk '{printf "%s\\n", $0}' app.private-key.pem)\"}" && unset KEY GHT
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app init
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app apply
   ```

6. **Wait for HTTPS.** Google issues each certificate 15 to 60 minutes after its name points at its address.

   ```sh
   gcloud components install gke-gcloud-auth-plugin
   export KUBECONFIG="$PWD/gke.kubeconfig"   # a file of its own; ~/.kube/config is never touched
   gcloud container clusters get-credentials CLUSTER --zone ZONE
   kubectl get managedcertificate -n codeaf-org   # wait for Active
   ```

7. **Claim it.** In a private terminal, print the one-time owner link and open it in WorkAF with
   "Join with a link". You are the owner; invite everyone else from the app.

   ```sh
   KUBE_CONTEXT=$(kubectl config current-context) NAMESPACE=codeaf-org ./deploy/org/kubernetes/local/operator-link.sh
   ```

   A server restart before you claim replaces the link. Run the helper again for the new one.
   The link is in the server's log until it is used, and GKE copies container logs to Cloud
   Logging, so anyone who can read the project's logs can read it: claim it promptly.

On EKS, AKS or a cluster you already run, skip steps 1 to 3 and use `terraform/environments/existing-cluster`
([below](#any-existing-cluster-eks-aks-or-another-provider)). Steps 4 to 7 stay the same, with your
provider's ingress and certificates in place of Google's.

## Local in five commands

Run from the repository root. Install Docker, k3d, kubectl, Helm, Terraform >= 1.6
(or OpenTofu), Python 3 and PyYAML first. The cluster pulls published images; no build,
provider credential or paid model is needed. Allow several GB of Docker disk and RAM.

```sh
export KUBECONFIG="$PWD/deploy/org/kubernetes/local/.state/kubeconfig"
./deploy/org/kubernetes/local/up.sh
terraform -chdir=deploy/org/kubernetes/terraform/environments/local init
terraform -chdir=deploy/org/kubernetes/terraform/environments/local apply -var="kubeconfig_path=$KUBECONFIG"
./deploy/org/kubernetes/local/smoke.sh
```

If a cluster already exists, up.sh reuses it. To reuse a dedicated kubeconfig, set
`KUBECONFIG` to that file in the first command instead. The scripts always use context
`k3d-codeaf-org`; they never read or write `~/.kube/config`. The namespace and Secret
are bootstrapped locally before Terraform installs the release. up.sh runs the original
`../setup.sh` in a private temporary directory and deletes its temporary `.env`; it
never creates or overwrites `deploy/org/.env` and never rotates an existing Secret.

The cluster is exactly one k3d server, zero agents, no load-balancer container,
Traefik disabled, `--kubelet-arg=pod-max-pids=1024`, k3s NetworkPolicy enforcement and
local-path storage. Its direct host mappings are:

| Service | Host address | NodePort | Pod port |
| --- | --- | --- | --- |
| codeaf | http://localhost:28787 | 30787 | 8787 |
| relay | http://localhost:28788 | 30788 | 8788 |
| agentfield | http://localhost:28080 | 30080 | 8080 |

No host listener uses 8787, 8788 or 8080. NodePorts are for the local trial; password
sign-in through a host port still needs HTTPS. smoke.sh signs in over loopback inside
codeaf, as the Compose smoke does. AgentField's admin gRPC port is never exposed.

The smoke script uses the checkout's `../scripts/smoke.py` inside the pods with
`kubectl exec`: control, org, job, relay, replacement of every pod, after, after-org and
relay-after. It also checks the relay volume contains a directory and no chat blobs.
It prints PASS/FAIL per section, exits nonzero on failure and leaves the stack running.
It consumes the first operator link and creates owner/Priya test accounts with a
random password retained only in the codeaf PVC. Run it on an unclaimed trial
organization; it is an acceptance test, not a production health monitor or an
idempotent rerun against an already claimed organization.

## Operator link and local teardown

For an unclaimed organization, run this in a private terminal:

```sh
./deploy/org/kubernetes/local/operator-link.sh
```

Its stdout is a secret one-time link. Do not paste it into logs or an issue. The helper
checks the link is still ready before printing it. After the smoke test, use the
existing account instead; a restart does not make a claimed organization claimable.
For other clusters, set dedicated `KUBECONFIG`, `KUBE_CONTEXT` and `NAMESPACE`.

To remove the app, run Terraform destroy with the same kubeconfig variable.
Helm removal deliberately retains StatefulSet PVCs; the locally bootstrapped Secret
and namespace remain too. Delete those only when their data is no longer needed.
`local/down.sh --delete-cluster` deletes **only** the k3d cluster named `codeaf-org`,
including all its volumes. Nothing automatically tears down the local proof cluster.

## GKE in two applies

Use an organization-owned project with billing enabled and the Compute, Kubernetes
Engine, IAM, Cloud Resource Manager and (if requested) Cloud Billing Budgets APIs
enabled. Authenticate the Google provider outside Terraform. There are no credentials
in this repository. Both roots require `project_id` and `allowed_organization_id`;
the cluster plan refuses a project whose organization does not match, including a
personal project with no organization. The app root checks ownership too.

Copy `terraform.tfvars.example` to `terraform.tfvars` separately in
`terraform/environments/gke/cluster` and `terraform/environments/gke/app`, then edit
the project, numeric organization ID, owner, zone and DNS names. Choose a remote
state backend using each root's commented `backend.tf.example` before sharing it.
Initialize each root, then perform the two separate applies:

```sh
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster init
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster apply
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app init
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app apply
```

The app reads the already-created cluster through data sources; Kubernetes and Helm
providers never depend on creating a cluster in the same apply. App inputs must name
the same project/zone/cluster. Provide optional credentials privately through
`TF_VAR_provider_keys` (a sensitive map of compose variable names), or use the
module's `existing_secret_name` interface for an externally managed Secret. Never put
credentials in Helm values. Terraform-managed secrets are stored in state even when
marked sensitive: protect state with encryption, restricted access and versioning.

The GKE values create separate GCE Ingresses and Google ManagedCertificates for
codeaf and relay, with BackendConfig health paths `/v1/about` and `/p/health` and a
one-hour backend timeout for live connections. These GKE CRDs must be installed by
the cluster. Read `kubectl get ingress -n codeaf-org`, point each DNS name at its
Ingress IP, and wait for certificate provisioning. HTTPS sign-in needs the final
public name and trusted proxy CIDRs; application apply succeeding does not prove
DNS, certificate issuance or a working external load balancer.

Cluster options worth knowing before the first apply:

- `reserve_ingress_ips` (default on) reserves one global address per hostname, so the
  DNS records can be made before the app exists and survive a rebuild. Pass the
  cluster output `ingress_ip_names` to the app root as `static_ip_names`; the cluster
  output `ingress_ips` holds the addresses to put in DNS.
- `backup_enabled` adds a daily Backup for GKE plan of the organization namespace,
  volumes and Secrets included, kept `backup_retain_days` days.
- `manage_node_iam` (default on) grants the node service account
  `roles/container.defaultNodeServiceAccount`, which needs Owner or Project IAM Admin.
  An operator with Editor sets it false: the cluster still builds, and a project admin
  runs the `node_iam_grant_command` output once so node logs and metrics are written.

## Any existing cluster: EKS, AKS or another provider

Use `terraform/environments/existing-cluster`. Copy its example tfvars, supply a
dedicated kubeconfig path/context, a supported ReadWriteOnce storage class, exposure
settings, trusted ingress proxy CIDRs, and the public codeaf and relay URLs. Initialize and apply that root.
Cloud authentication helpers in your kubeconfig must already work. No Google
provider is used. The cluster must enforce NetworkPolicies and provide persistent
volumes; installing a chart cannot supply those capabilities.

For direct Helm use, create the namespace and the existing Secret first, then:

```sh
helm upgrade --install codeaf-org deploy/org/kubernetes/chart -n codeaf-org \
  -f /path/to/non-secret-values.yaml --set existingSecret=codeaf-org
```

Use separate namespaces for separate organizations: Service names intentionally
match Compose, so two releases cannot share one namespace.

## Chart values

Helm merges values after the safe defaults. Terraform's org-release module accepts a
`values_file`, non-secret `overrides` and additional YAML layers, and always supplies the Secret name last.
The local, existing-cluster and GKE app roots expose `overrides` for options such as
a pinned image tag, per-image references and service resources.

| Value | Meaning/default |
| --- | --- |
| `registry`, `tag` | `agentfield`, `dev`, matching `images.env`. Pin a published **12-character commit tag** for deployments you keep. |
| `images` | Full image reference per image: codeaf, agentfield, swe-af, pr-af, modelstub, gitstub. Server/runner/relay/sessionhost share the codeaf image. |
| `pullPolicy` | `IfNotPresent`; use `Always` when deliberately following mutable `dev`. |
| `existingSecret` | One existing Secret, default `codeaf-org`; the chart never creates secrets. |
| `storageClass`, `persistence.size` | Cluster default / 5 Gi per stateful pod; local 1 Gi with local-path, GKE standard-rwo. Existing claims are not migrated. |
| `resources` | Default requests 50m/96 Mi, limits 2 CPU/1 Gi. Local 25m/64 Mi, 2 CPU/768 Mi. Each service can override `resources` and `storageSize`. |
| `codeaf.publicUrl` | Public HTTPS URL (no path); its authority sets `CODEAF_PUBLIC_DOMAIN`. Empty locally. |
| `codeaf.orgName`, `relayUrl`, `trustedProxies` | Organization name, public relay URL and proxy CIDRs. Relay needs its own hostname, never a path prefix. |
| `<service>.env` | Non-secret compose environment overrides. YAML names are `sweAf`/`prAf`; the remaining service names are unchanged. Dedicated values take precedence where provided. |
| `agentfield.config` | Non-secret YAML mounted at `/etc/agentfield/agentfield.yaml`. Storage env remains local SQLite/Bolt; this recipe does not deploy PostgreSQL. |
| `<service>.replicas` | One by default. Five singleton services reject values above one. Runners have distinct pod-derived IDs and PVCs. |
| `sweAf.multiInstance` | False; multiple replicas require explicit true **and** an AgentField control plane with node instances. Today's second swe-planner replaces the first node link. |
| `sweAf.gomaxprocs`, `maxConcurrent` | 2 and 2; `GOMAXPROCS` and `AFORGE_MAX_CONCURRENT` bound runtime work. <!-- legacy-name: upstream runtime identifier. --> The former doubled builds per container in the design study's stress test. |
| `sessionhost.enabled` | False; explicitly opt in only on a cluster that passes its fencing probe. |
| `runner.seccompProfile` | `RuntimeDefault`. A runner refuses every factory step until its nodes have Landlock and this profile allows user namespaces: `Unconfined`, or `Localhost` with `localhostProfile`. Only the runner's may change; see "Runners and the fence". |
| `runner.appArmorProfile` | Unset (the node's runtime default). On a node whose runtime-default AppArmor profile denies mounts (Ubuntu's `cri-containerd.apparmor.d`), set `Unconfined` or a `Localhost` profile, or every step's commands fail with "jail: permission denied". Only the runner's may be set. |
| `<service>.nodeSelector`, `tolerations` | Empty. Place a service on a node pool, e.g. runners on a pool whose kernel has Landlock. `stub` places both stubs. |
| `stub.enabled`, `stub.git.enabled` | False/false. Local model stub on; optional git host is a separate switch requiring `GITSTUB_TOKEN` in the Secret. Stub endpoints/models override the production settings, spending nothing. |
| `networkPolicy.enabled`, `extraPrivateCidrs` | True, empty list. Add non-RFC1918 Pod/Service/private CIDRs to internet-rule exclusions. |
| `networkPolicy.runnerInternet` | True. Runners may reach the public internet on TCP 443/80 so jobs can fetch packages and run tests. False seals them. |
| `expose.type` | `none`, `nodePort`, `loadBalancer` or `ingress`. No public exposure by default. |
| `expose.codeaf/relay/agentfield` | `enabled`, per-service `type`, `nodePort`, `host`, `annotations`. AgentField exposure defaults off; Compose also publishes it for operators. |
| `expose.ingress` | `className`, common `annotations`, existing `tlsSecret`. Per-service annotations can select cert-manager or Google-managed certificates. GKE annotations create ManagedCertificate/BackendConfig resources. |

Secrets use the same names as Compose's `.env`: required AgentField key, server
sealing key, hosted shared secret and the three Factory model accesses. Terraform
also generates the factory token and gitstub access. Optional keys include
`OPENROUTER_API_KEY`, `GH_TOKEN`, `CODEAF_FACTORY_MODEL_KEY`,
`CODEAF_HOSTED_MODEL_KEY` and `CODEAF_SMTP_URL`. Only codeaf holds actual model
provider keys; runner/SWE/PR receive their own Factory model-door access instead.
Sessionhost receives only its shared hosted secret. In stub mode, the model door
uses a generated service access as its dummy upstream key, never a real provider key.

## Singletons, security and process limits

codeaf, agentfield, relay, sessionhost and pr-af are single-replica StatefulSets with
separate PVCs. codeaf's budget admission and active registries are process-local;
AgentField uses local SQLite/Bolt; relay keeps a device directory; sessionhost has
one endpoint and active user/process state; PR-AF callbacks are not instance-aware.
The chart fails rendering rather than offering unsafe replicas. SWE-AF and runners
also use StatefulSets, so every ordinal has a private home/workspace claim. Runner
`CODEAF_FACTORY_NODE_ID` comes from `metadata.name`; no runner shares another's home.

Published entrypoints briefly run as root to own fresh volumes, then become uid
10001 (codeaf roles), 65532 (AgentField), 10002 (SWE) or 10003 (PR). This preserves
the images' startup contract; a Restricted Pod Security namespace will reject these
root-starting images. Containers use RuntimeDefault seccomp (a runner may set its own; see "Runners and the fence") and disallow privilege escalation. No pod
gets a Kubernetes service-account token. Sessionhost
stays root with **only SETUID, SETGID, CHOWN, KILL, SETPCAP**, `cap_drop=ALL`, and
`CODEAF_SESSIONHOST_REQUIRE=uid+fence`. There is no privileged pod, host networking,
host filesystem mount or fencing bypass. Run `kubectl exec sessionhost-0 -- codeaf
sessionhost probe` after enabling it. If UID switching/Landlock is unavailable under
your kernel/runtime/security policy, hosted chats must stay disabled; do not weaken
`CODEAF_SESSIONHOST_REQUIRE` to get a green health check. Docker Desktop LinuxKit
kernels without Landlock, including 6.12.54-linuxkit, refuse the probe even when
UID switching and all five capabilities are available.

NetworkPolicies allow DNS (port 53 to any resolver, so node-local DNS caches such as GKE's default one keep
working) and the inventory's directed service connections. The cost: a service with no internet rule (relay,
agentfield, runner, the stubs) can still send DNS queries to an outside resolver, a channel compromised code could
use. Where the cluster's resolver addresses are known and fixed, narrow that rule in your own policy. The
sessionhost can reach codeaf on 8787 and the internet on TCP 443/80/22/9418; it
cannot reach AgentField or another application service. Internet rules exclude
RFC1918, link-local (including metadata) and CGNAT; add custom cluster CIDRs as
needed.

Runners reach the public internet on TCP 443/80 by default (`networkPolicy.runnerInternet`), because a job
fetches its packages (Go modules, npm, PyPI, crates) and runs its tests there; a sealed runner cannot run a Go
test on a fresh checkout. A NetworkPolicy cannot name sites, so allowlists and traffic logs belong one level down,
in the cloud provider's firewall for the runner node pool: on GKE, a Cloud NGFW firewall policy with FQDN objects
and firewall rules logging, targeted at the runner pool's nodes; on other clouds, the equivalent egress firewall
or proxy. Set `networkPolicy.runnerInternet=false` to keep runners to DNS, codeaf and AgentField. No IPv6 internet egress is allowed by this IPv4 recipe. Policies require an
enforcing CNI; they are not implemented by Helm itself.

Kubernetes PID limits are **pod-level kubelet settings**, not a container resource
field; threads count. k3d sets 1024; GKE sets `kubelet_config.pod_pids_limit=4096`
(default, supported range 1024–4194304). A container's own `pids.max` may say `max`
while its parent pod cgroup enforces 1024. Inspect the parent on the node:

```sh
pod_uid=$(kubectl -n codeaf-org get pod swe-af-0 -o jsonpath='{.metadata.uid}')
docker exec k3d-codeaf-org-server-0 cat "/sys/fs/cgroup/kubepods/burstable/pod${pod_uid}/pids.max"
```

## Runners and the fence

A factory step's commands run under codeaf's whole fence: **Landlock, user namespaces and mounts**. The fence keeps a
step's commands out of the factory's own records on the runner, beside the job's worktree. Where a runner can
apply only part of it, or none, it refuses the step with the reason, and no command runs. Three things stand in the
way on a default cluster:

- **The node's kernel needs Landlock.** GKE's default node image (Container-Optimized OS) has none. GKE's Ubuntu
  image has it (Landlock ABI 4 on 6.8 kernels is enough for a runner; hosted chats need more). Docker Desktop's
  LinuxKit kernels have none either, so local k3d runners refuse steps.
- **The container needs user namespaces.** RuntimeDefault seccomp refuses them. Set `runner.seccompProfile` to
  `Unconfined`, or to a `Localhost` profile that is the runtime default plus `unshare` and `clone` with namespace
  flags. Only the runner's profile may change; the chart refuses any other service's.
- **The fence mounts inside its namespace.** A node's runtime-default AppArmor profile can deny every mount
  (Ubuntu's `cri-containerd.apparmor.d` does). Set `runner.appArmorProfile` to `Unconfined`, or to a
  `Localhost` profile that allows the fence's mounts.

`Unconfined` seccomp and AppArmor widen what a step's commands can ask of the node's kernel. Keep runners on nodes of their own, so a
kernel escape from a step reaches runners and not the organization server and its keys. The GKE cluster root's
`runner_pool` creates that pool (Ubuntu, labelled and tainted `codeaf.dev/pool=runner`); its output
`runner_placement` is the app root's `overrides.runner`:

```hcl
overrides = { runner = {
  nodeSelector    = { "codeaf.dev/pool" = "runner" }
  tolerations     = [{ key = "codeaf.dev/pool", operator = "Equal", value = "runner", effect = "NoSchedule" }]
  seccompProfile  = { type = "Unconfined" }
  appArmorProfile = { type = "Unconfined" }
} }
```

Check a runner after it starts. The sessionhost's probe reports the fence this kernel and container allow; a
runner needs `"fence_mode": "full"` (the probe's other fields are about hosted chats, and it needs a throwaway
secret to start):

```sh
kubectl -n codeaf-org exec runner-0 -- sh -c \
  'CODEAF_SESSIONHOST_SECRET=$(head -c 24 /dev/urandom | base64) codeaf sessionhost probe' | grep -E 'fence_mode|mount_error'
```

The probe makes `/` recursively private in a throwaway namespace and tries the fence's bind, tmpfs and
read-only mounts on temporary folders. A denial can leave `"userns": true` and `"fence_mode": "landlock"`
with `"mount_error": "mount / rprivate failed (EACCES): check AppArmor and seccomp profiles"`.
The runner refuses the step before its first command. Check both runner profiles above, recreate the pod
and run the probe again.

## GCP costs and guardrails

Defaults create a **zonal Standard** cluster, a VPC-native subnet, no default node
pool, and one autoscaling pool: e2-standard-4, **min 1 / max 3**, 50 GB pd-balanced
per node, Regular release channel, Workload Identity and Dataplane V2 policies.
`spot=false`; enabling spot lowers VM cost but permits interruptions. This is one
zone, so a zone outage takes the organization offline.

Billable items include node VMs while idle, every node's boot disk, each PVC's
persistent disk, cluster management beyond any applicable free allowance, public
IPv4 addresses, separate Ingress/load-balancing resources for codeaf and relay,
network egress, and logging/monitoring ingestion and retention. A requested storage
size may be rounded to the driver's minimum. The storage class does not cap total
storage usage. Prices depend on region and billing terms; this recipe makes no
fixed dollar estimate and makes no claim that it runs free.

Private nodes are **off**. Turning `private_nodes=true` adds a Cloud Router and
**paid Cloud NAT** (gateway, processed traffic and addresses), needed for private
nodes' image pulls/internet access. It leaves the API endpoint public for access
from your workstation; production API access restrictions need your network plan.

The max-node cap is six; max_nodes cannot exceed it, and min must not exceed max.
`runner_pool` (off by default) adds a second autoscaling pool, e2-standard-4 **min 1 / max 2**, billed like the
first; the two pools' max_nodes together must stay within the cap.
Only e2-standard-2/4/8 are accepted unless
`allow_unlisted_machine_type=true` is explicitly set. `app=codeaf-org`, `env` and
`owner` label the cluster and nodes; GCP networks, subnets, routers and service
accounts do not support these arbitrary resource labels, so names/descriptions
identify those resources. Namespace/application labels identify the release.

When `billing_account_id` is set, Terraform creates a project-filtered USD monthly
budget (default **100 USD**) with alerts at **50/90/100%** to billing's default
recipients. Budget notifications need billing permissions. **A budget alerts; it
is not a spending cap, and notifications may lag usage.** The organization check,
small allowlist and bounded pool reduce surprises; owners must still monitor bills.

## GKE teardown and backups

Back up the server sealing key and all PVC data before teardown; losing the key
makes stored credentials unreadable. Back up application data consistently while
writers are stopped. Keeping one replica does not substitute for backups.

1. Destroy the app root first, after backing up. **Destroying the app root deletes the
   organization:** it removes the namespace it created, and with it every PVC, whose
   `standard-rwo` disks are then deleted, and the Terraform-owned Secret that holds the
   server sealing key. (A bare `helm uninstall` keeps StatefulSet PVCs; Terraform destroy
   does not stop there.) Retained disks, ingress addresses and snapshots can continue to
   cost money.
2. Set `deletion_protection=false` in the cluster tfvars and **apply** the cluster
   root. A destroy flag alone cannot bypass GKE deletion protection.
3. Destroy the cluster root. Confirm disks, load balancers, external IPs, NAT,
   snapshots and any separately created DNS/state buckets are accounted for.
   Remote state buckets and preexisting project/billing resources are not deleted.

## Limits and checks

This recipe does not deploy object storage, PostgreSQL for AgentField, sessionhost
pooling, automatic backups, or production recovery/HA. Multi-instance SWE-AF needs
AgentField node instances before it is safe. Local-path data survives a pod
replacement but not deletion of the k3d cluster. GKE resources, organization
ownership checks against real project ancestry, certificates, cloud CNI behavior
and billing have to be verified later with organization credentials. No cloud plan
is part of the offline check.

Run `./deploy/org/kubernetes/check.sh` (or `TF=tofu`): chart lint/render for all three
values files, exposure modes, singleton/SWE refusals, per-service Compose environment
parity including opt-in profiles, private PVCs/identities, secret references, fencing
capabilities, network-policy shape, smoke identity regression, Terraform formatting,
then init with backend disabled and validate for all four roots. Missing Helm or
Terraform skips that portion cleanly; Python/PyYAML remain test dependencies. Provider
versions are pinned, with lock hashes for darwin_arm64, linux_amd64 and linux_arm64.

CI integration is deliberately left unchanged: the `gate-selftest` job in
`.github/workflows/org-images.yml`, beside `compose_profiles_test.sh`, is the place
to run `deploy/org/kubernetes/check.sh` after installing Helm/Terraform/PyYAML. The
live k3d smoke belongs in a separately provisioned integration environment.
