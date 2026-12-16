# Google GKE

This guide is for operators deploying a codeaf organization on Google Cloud using our two-apply Terraform setup (`gke/cluster` followed by `gke/app`). By the end, you will have a guarded GKE cluster with an Ubuntu runner pool, Google ManagedCertificates, and a claimed organization.

This path is tested live on Google Cloud. Run every command from the repository root.

## Prerequisites

- `gcloud`, Terraform 1.6 or newer (or OpenTofu), `kubectl`, and `helm`.
- A Google Cloud project with billing enabled that sits **directly under your company's Google Cloud organization**. Both Terraform roots check `project_id` against `allowed_organization_id` and refuse personal projects; projects nested inside a folder are also refused for now.
- Authenticate the Google provider outside Terraform; there are no credentials in this repository.

## Step by step

### 1. Sign in, choose the project, and enable APIs

Note the numeric organization ID printed by the last command; the guardrail refuses any other.

```sh
gcloud auth login && gcloud auth application-default login
gcloud config set project PROJECT && gcloud auth application-default set-quota-project PROJECT
gcloud services enable compute.googleapis.com container.googleapis.com iam.googleapis.com \
  cloudresourcemanager.googleapis.com gkebackup.googleapis.com
gcloud projects describe PROJECT --format='value(parent.type,parent.id)'   # organization 123456789012
```

If you plan to enable budget alerts (`billing_account_id`), also enable `billingbudgets.googleapis.com`.

### 2. Create a private bucket for Terraform state

Terraform state stores generated secrets even when marked sensitive. Protect state with encryption, restricted access and versioning before sharing it.

```sh
gcloud storage buckets create gs://PROJECT-codeaf-tfstate --location=REGION \
  --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://PROJECT-codeaf-tfstate --versioning
```

In both `deploy/org/kubernetes/terraform/environments/gke/cluster` and `deploy/org/kubernetes/terraform/environments/gke/app`, copy the commented `backend.tf.example` to `backend.tf` and configure a remote state backend (either that `gcs` bucket with a distinct `prefix` for each root, or another backend such as the `s3` example in the same file).

### 3. Create the cluster (first apply)

Copy `terraform.tfvars.example` to `terraform.tfvars` in `deploy/org/kubernetes/terraform/environments/gke/cluster` and set:

- `project_id`, `allowed_organization_id`, `zone`, and `owner`.
- `runner_pool = { enabled = true }`: adds an Ubuntu node pool (`UBUNTU_CONTAINERD`, labelled and tainted `codeaf.dev/pool=runner`) only factory runners use, because GKE's default Container-Optimized OS has no Landlock and runners there refuse every factory step.
- Optional cluster options worth choosing before the first apply:
  - `reserve_ingress_ips` (default `true`): reserves one global static IP per hostname so DNS records can be created before the app exists and survive a rebuild.
  - `backup_enabled = true` (default `false`): adds a daily Backup for GKE plan of the organization namespace, volumes and Secrets included, kept `backup_retain_days` days (default `14`).
  - `manage_node_iam = false` (default `true`): by default Terraform grants the node service account `roles/container.defaultNodeServiceAccount`, which requires Owner or Project IAM Admin. If your role is Editor, set `manage_node_iam = false`; the cluster still builds, and a project admin runs the `node_iam_grant_command` output once so nodes can write logs and metrics.
  - `machine_type`, `max_nodes`, `private_nodes`, `billing_account_id`: see [GCP costs and guardrails](#gcp-costs-and-guardrails).

Apply the cluster root:

```sh
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster init
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster apply
```

Save its outputs: `ingress_ips` (two fixed addresses when `reserve_ingress_ips` is `true`, the default), `ingress_ip_names`, and `runner_placement` (plus `node_iam_grant_command` when `manage_node_iam = false`).

### 4. Point your two DNS names at `ingress_ips`

Create an `A` record for each hostname pointing at its `ingress_ips` address.

- On Cloudflare, use **DNS only** (grey cloud); a proxied record prevents Google from issuing the certificate.
- No DNS access yet? `org.203-0-113-10.sslip.io` resolves to `203.0.113.10` with no setup (put your own IP, using dashes for dots). HTTPS password sign-in needs the final public name and trusted proxy CIDRs (`values-gke.yaml` sets Google's load-balancer proxy CIDRs), so moving to your own domain later means everyone reconnects once.

### 5. Install the organization (second apply)

The `gke/app` root reads the already-created cluster through data sources; Kubernetes and Helm providers never depend on creating a cluster in the same apply. Its inputs must name the same `project_id`, `zone`, and `cluster_name`.

Copy `terraform.tfvars.example` to `terraform.tfvars` in `deploy/org/kubernetes/terraform/environments/gke/app` and set:

- `project_id`, `allowed_organization_id`, `cluster_name`, and `zone` matching Step 3.
- `public_url` and `relay_url` to your two HTTPS names.
- `static_ip_names` to the `ingress_ip_names` output from Step 3.
- `overrides.runner` to the `runner_placement` output (see [Runners and the fence](runners.md) for why both `Unconfined` profiles are required).
- `overrides.codeaf.env` for your chosen GitHub App ([operator guide](../../README.md#github-app) and [Install on any cluster](install.md#3-write-a-values-file)).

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

Pass provider keys privately through `TF_VAR_provider_keys` (a sensitive map of Compose variable names, including a `GH_TOKEN` that lets PR-AF clone your private repositories) without writing them to a file or shell history—or use the `org-release` module's `existing_secret_name` for an externally managed Secret. Omit `CODEAF_GITHUB_APP_PRIVATE_KEY` when using the shared App. Never put credentials in Helm values.

```sh
read -rs KEY && read -rs GHT \
  && export TF_VAR_provider_keys="{OPENROUTER_API_KEY=\"$KEY\", GH_TOKEN=\"$GHT\", CODEAF_GITHUB_APP_PRIVATE_KEY=\"$(awk '{printf "%s\\n", $0}' app.private-key.pem)\"}" \
  && unset KEY GHT
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app init
terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app apply
```

What `chart/values-gke.yaml` sets up: separate GCE Ingresses and Google `ManagedCertificate` objects for `codeaf` and `relay`, with `BackendConfig` health paths `/v1/about` and `/p/health`, a one-hour backend timeout (`timeoutSec: 3600`), `standard-rwo` storage, and Google load-balancer proxy CIDRs (`35.191.0.0/16,130.211.0.0/22`). These GKE CRDs must be installed by the cluster (GKE Standard installs them by default). Application apply succeeding does not prove DNS, certificate issuance, or a working external load balancer.

### 6. Wait for HTTPS certificates

Google issues each certificate 15 to 60 minutes after its DNS name points at its Ingress IP (`kubectl get ingress -n codeaf-org`).

```sh
gcloud components install gke-gcloud-auth-plugin
export KUBECONFIG="$PWD/gke.kubeconfig"   # a file of its own; ~/.kube/config is never touched
gcloud container clusters get-credentials CLUSTER --zone ZONE
kubectl get managedcertificate -n codeaf-org   # wait for Active
```

### 7. Verify the runner and claim the organization

Run the runner fence probe ([Runners and the fence](runners.md#verify-the-runner-with-the-probe)), then print the one-time owner link in a private terminal and open it in WorkAF (**Join an organization...**):

```sh
KUBE_CONTEXT=$(kubectl config current-context) NAMESPACE=codeaf-org \
  ./deploy/org/kubernetes/scripts/operator-link.sh
```

**GKE log warning:** The link stays in `codeaf-0`'s container log until used, and GKE copies container logs to Cloud Logging, so anyone who can read the project's logs can read it. Claim it promptly. If `codeaf-0` restarts before you claim, run the helper again for the new link.

On Amazon EKS, Azure AKS, or another cluster you already run, skip Steps 1 to 3 and deploy with [Install on any cluster](install.md) (plain Helm, `terraform/environments/existing-cluster`, or raw YAML). Steps 4 to 7 (DNS, install, HTTPS verification, runner probe, and claim) stay the same, with your provider's Ingress and certificates in place of Google's.

## GCP costs and guardrails

- **Cluster defaults:** A **zonal Standard** cluster, VPC-native subnet, no default node pool, and one autoscaling pool (`e2-standard-4`, **min 1 / max 3**, 50 GB `pd-balanced` per node, Regular release channel, Workload Identity, Dataplane V2 NetworkPolicies, `kubelet_config.pod_pids_limit = 4096` within GKE's supported range 1024–4194304). `spot = false`; enabling spot lowers VM cost but permits interruptions. Because this is a single zone, a zone outage takes the organization offline.
- **Runner pool:** `runner_pool` (off by default) adds a second autoscaling pool (`e2-standard-4`, **min 1 / max 2**), billed like the first.
- **Caps and allowlists:** The combined `max_nodes` across both pools cannot exceed `max_nodes_cap` (default **6**), and `min_nodes` cannot exceed `max_nodes`. Only `e2-standard-2`, `e2-standard-4`, and `e2-standard-8` are accepted unless `allow_unlisted_machine_type = true` is explicitly set.
- **Labels:** `app=codeaf-org`, `env`, and `owner` label the cluster and nodes. GCP networks, subnets, routers, and service accounts do not support arbitrary labels, so names and descriptions identify those resources; namespace and application labels identify the release.
- **Private nodes:** `private_nodes` is **off** by default. Setting `private_nodes = true` adds a Cloud Router and **paid Cloud NAT** (gateway, processed traffic and addresses) so private nodes can pull images and reach the internet. The Kubernetes API endpoint remains public for workstation access; restricting API access requires your own network plan.
- **Billable items:** Node VMs while idle, every node's boot disk, each PVC's persistent disk, cluster management beyond any applicable free allowance, public IPv4 addresses, separate Ingress/load-balancing resources for `codeaf` and `relay`, network egress, and logging/monitoring ingestion and retention. A requested storage size may be rounded up to the driver's minimum, and the StorageClass does not cap total storage usage. Prices depend on region and billing terms; this recipe makes no fixed dollar estimate and makes no claim that it runs free.
- **Budget alerts:** When `billing_account_id` is set, Terraform creates a project-filtered USD monthly budget (default **100 USD**) with alerts at **50%, 90%, and 100%** to billing's default recipients (requires billing permissions). **A budget alerts; it is not a spending cap, and notifications may lag usage.** Owners must still monitor bills.

## GKE teardown

Back up `CODEAF_SERVER_KEY` and all PVC data while writers are stopped before tearing down ([Operations](operations.md#backups-and-restore)). Keeping one replica does not substitute for backups.

1. **Destroy the app root first.** **Destroying `gke/app` deletes the organization:** it removes the namespace it created, every PVC (whose `standard-rwo` disks are then deleted), and the Terraform-owned Secret holding `CODEAF_SERVER_KEY`. (A bare `helm uninstall` keeps StatefulSet PVCs; Terraform destroy does not stop there.)

   ```sh
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/app destroy
   ```

2. **Disable deletion protection and apply the cluster root.** A destroy flag alone cannot bypass GKE deletion protection. Set `deletion_protection = false` in `gke/cluster/terraform.tfvars`, then apply:

   ```sh
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster apply
   ```

3. **Destroy the cluster root.**

   ```sh
   terraform -chdir=deploy/org/kubernetes/terraform/environments/gke/cluster destroy
   ```

4. **Check for leftover billable resources.** Confirm disks, load balancers, external IPs, Cloud NAT, snapshots, and any separately created DNS records or remote state buckets are accounted for. Retained disks, ingress addresses and snapshots continue to cost money. Remote state buckets and preexisting project or billing resources are not deleted by Terraform.

## Next

- Check runner fencing details in [Runners and the fence](runners.md).
- Explore chart and Terraform options in [Configuration](configuration.md).
- Plan backups, upgrades and log checks in [Operations](operations.md).
- Review security boundaries in [Security](security.md).
