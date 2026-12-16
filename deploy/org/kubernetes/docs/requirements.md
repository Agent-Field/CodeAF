# Requirements

This checklist is for operators preparing any Kubernetes cluster before installing a codeaf organization. By the end, you will know whether your cluster, runner nodes, DNS, keys and workstation tools are ready.

## 1. A Kubernetes cluster

Your cluster must provide two platform capabilities that a Helm chart cannot supply on its own:

- **ReadWriteOnce persistent volumes.** Each stateful pod claims its own volume (5 Gi by default).
  Check with:
  ```sh
  kubectl get storageclass
  ```
  Confirm a ReadWriteOnce StorageClass exists. Note its exact name so you can set `storageClass` explicitly in your values file.

- **NetworkPolicy enforcement.** The chart creates NetworkPolicies for every pod, but policies do nothing unless your CNI enforces them.

  | Platform | Enforced by default? | How to enable or check |
  | --- | --- | --- |
  | Google GKE (Dataplane V2) | Yes (cannot be disabled) | Built in; default on Autopilot and recommended for Standard |
  | k3s / k3d | Yes (embedded kube-router) | On unless started with `--disable-network-policy` |
  | Amazon EKS | No | Enable `enableNetworkPolicy: "true"` on the `vpc-cni` add-on ([Amazon EKS](aws-eks.md)) |
  | Azure AKS | No | Create the cluster with Azure CNI powered by Cilium, or set `--network-policy` ([Azure AKS](azure-aks.md)) |
  | kind / DOKS / Linode LKE / other | Unconfirmed or varies | Apply a test deny-all NetworkPolicy in a scratch namespace and confirm traffic is blocked |

- **One namespace per organization.** Service names intentionally match Compose (`codeaf`, `relay`, `agentfield`, and so on). Two releases cannot share a namespace.

## 2. Runner nodes

Factory steps run inside codeaf's fence: **Landlock, unprivileged user namespaces, and mounts inside that namespace**. Without all three, the runner refuses every factory step before any command runs.

- Put runners on a dedicated node pool labelled and tainted `codeaf.dev/pool=runner:NoSchedule` so the `Unconfined` runner security profiles stay isolated from the organization server and its keys.
- The runner nodes need a Linux kernel with **Landlock active** in the kernel's LSM list and unprivileged user namespaces enabled; codeaf uses whatever Landlock version the kernel offers. Use **Landlock version 2 or newer** (Linux 5.19 or newer, unless the distribution backports): version 1 (Linux 5.13 to 5.18) always refuses moving or linking a file into another folder, which breaks many builds. We run runners on version 4 (GKE Ubuntu, Linux 6.8).
- Check on a runner node before or after joining it:
  ```sh
  uname -r
  cat /sys/kernel/security/lsm          # look for landlock
  sysctl user.max_user_namespaces       # must be greater than 0
  ```
- For per-OS details and the post-install probe, see [Runners and the fence](runners.md).

## 3. Ingress controller and HTTPS

- **Two DNS names.** One for the organization server (for example `org.example.com`) and one for the relay (for example `relay.example.com`). The relay must have its own hostname; it cannot sit behind a path prefix.
- **HTTPS with hour-long connections.** Password sign-in requires HTTPS, and live organization streams stay open for up to an hour.
  - Do **not** deploy the community `ingress-nginx` controller or the AKS application routing add-on (which is built on it): `kubernetes/ingress-nginx` was retired and archived in March 2026 with no further security fixes.
  - Our generic guide uses **Traefik** (maintained, implements `networking.k8s.io/v1` Ingress) with its `websecure` timeouts raised to `3600s`, paired with **cert-manager**. Any other maintained Ingress controller works if it supports hour-long connections and WebSockets.
  - The chart creates `networking.k8s.io/v1` Ingress objects; it does not yet render Gateway API (`HTTPRoute`) resources.
  - Check your existing IngressClasses with:
    ```sh
    kubectl get ingressclass
    ```
- **Trusted proxy CIDRs.** You need the CIDR of the proxy or load balancer that terminates HTTPS and sets `X-Forwarded-For` (`codeaf.trustedProxies`). Without it, the server treats requests as plain HTTP and refuses password sign-in.

## 4. Keys and GitHub access

- **Model provider key (`OPENROUTER_API_KEY`).** Required for real factory jobs. Kept only in the Kubernetes Secret on `codeaf`; runner, SWE-AF and PR-AF use generated Factory model-door tokens instead.
- **GitHub access:**
  - A **GitHub App** for sign-in and repository access ([operator guide](../../README.md#github-app)): either your own GitHub App (App ID, Client ID, and private key `.pem` in the Secret) or the shared Agent-Field App (Client ID, URL slug and display name).
  - A **`GH_TOKEN`** that lets PR-AF read and clone your private repositories for pull request reviews.
- **Generated internal secrets.** Created once by [`scripts/create-secret.sh`](../scripts/create-secret.sh) (plain Helm) or by the Terraform module. Never put secrets in Helm values.

## 5. Workstation tools

Install and verify the tools you need for your chosen path:

| Tool | Required for | Check |
| --- | --- | --- |
| `kubectl` | All paths | `kubectl version --client` |
| `helm` (v3) | Generic Helm, raw YAML, checks | `helm version` |
| `python3` | `scripts/create-secret.sh`, `scripts/operator-link.sh`, checks | `python3 --version` |
| `terraform` >= 1.6 or `tofu` | Terraform paths (`existing-cluster`, GKE, local) | `terraform version` |
| Cloud CLI (`aws` + `eksctl`, `az`, or `gcloud`) | Creating a cloud cluster | `aws --version`, `eksctl version`, `az version`, `gcloud version` |
| Docker + `k3d` + PyYAML | Local trial and offline checks | `k3d version && python3 -c "import yaml"` |

## 6. Sizing

A small team runs comfortably on:

- **Org node pool:** 1 to 3 nodes of 4 vCPU / 16 GB RAM (for example `e2-standard-4`, `m6i.xlarge`, or `Standard_D4s_v5`).
- **Runner node pool:** 1 to 2 nodes of the same size (dedicated to `codeaf.dev/pool=runner`). For GKE sizing, pricing notes, and guardrails, see [GCP costs and guardrails](google-gke.md#gcp-costs-and-guardrails).
- **Storage:** 5 Gi per stateful pod by default (6 stateful pods with `sessionhost` off, 30 Gi total before scaling runners). Adjust `persistence.size` or per-service `<service>.storageSize` as repositories grow.
- **Hosted chats (`sessionhost`):** Off by default. Leave it off unless your nodes run Linux 6.12 or newer with Landlock version 6 (which GKE's current node images do not offer) and pass the sessionhost probe ([Security](security.md#hosted-chats-and-sessionhost)).

## Next

- Ready to deploy on an existing cluster? Go to [Install on any cluster](install.md).
- Need to create a cluster first? Choose [Amazon EKS](aws-eks.md), [Azure AKS](azure-aks.md), [Google GKE](google-gke.md) or [Local k3d](local.md).
- Unsure about runner node kernels? Read [Runners and the fence](runners.md).
