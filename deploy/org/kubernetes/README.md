# A codeaf organization on Kubernetes

This folder deploys a self-hosted codeaf organization on any Kubernetes cluster using one Helm chart. It runs the published multi-architecture (`linux/amd64` and `linux/arm64`) organization images in separate pods. By the end, you will have an isolated organization stack running in its own namespace, ready to claim from the WorkAF desktop app or the terminal.

[Compose](../compose.yaml) owns the service contract, and the [operator guide](../README.md) explains accounts, spend, HTTPS, backups and the relay. This stack preserves local disk state and singleton boundaries; it is not a highly available deployment.

## What it deploys

One release in its own namespace (`codeaf-org` by default) runs these StatefulSet pods (the [operator guide](../README.md#what-it-runs) describes each one):

- `codeaf-0`: the organization server. People join it from WorkAF or the CLI.
- `relay-0`: the organization's relay, so members' computers can pair and open each other's chats.
- `agentfield-0`: the AgentField control plane that routes factory work.
- `runner-0`: the factory runner, where a job's steps run. Raise `runner.replicas` to run more runners.
- `swe-af-0` and `pr-af-0`: the reasoner nodes that build an issue into a pull request and review it.
- `sessionhost-0` (off by default): runs hosted chats. It needs Linux 6.12 or newer with Landlock version 6 (which GKE's current node images do not offer); while it is off, members' chats run on their own computers and factory jobs still run on the cluster's runners.

## Pick your path

| Where you deploy | Start here | What it uses |
| --- | --- | --- |
| Any existing Kubernetes cluster | [Install on any cluster](docs/install.md) | Helm (or Terraform / raw YAML), Traefik, cert-manager |
| Amazon EKS | [Amazon EKS](docs/aws-eks.md) | `eksctl`, VPC CNI NetworkPolicy, EBS CSI (`gp3`), AWS Load Balancer Controller |
| Azure AKS | [Azure AKS](docs/azure-aks.md) | `az aks`, Azure CNI powered by Cilium, `managed-csi`, Traefik, cert-manager |
| Google GKE | [Google GKE](docs/google-gke.md) | Two-stage Terraform (`gke/cluster` then `gke/app`), GCE Ingress, ManagedCertificates |
| Laptop trial (no cloud, no keys) | [Local k3d](docs/local.md) | k3d, Terraform, scripted model stub, offline smoke test |

**Tested on:** We run this stack live on Google GKE (the two-apply Terraform path with an Ubuntu runner pool) and on local k3d (the scripted-model smoke test). The generic path (Option A plain Helm with Traefik and cert-manager, and Option C raw YAML) was run end to end on a local k3d cluster on 2026-12-16, including the claim over HTTPS; the runner probe cannot pass on Docker Desktop (no Landlock), as [Runners and the fence](docs/runners.md) says. The Amazon EKS and Azure AKS guides are written from AWS and Microsoft documentation and have not yet been run end to end by us.

## Generic install in six steps

If you already have a Kubernetes cluster that meets the [requirements](docs/requirements.md):

1. Prepare a namespace (skip if letting Option B Terraform create it), a ReadWriteOnce StorageClass, an Ingress controller that allows hour-long connections, and HTTPS certificates ([install guide](docs/install.md#1-prepare-the-cluster)).
2. Create the organization Secret with [`scripts/create-secret.sh`](scripts/create-secret.sh), or let Option B Terraform generate it ([install guide](docs/install.md#2-create-the-secret)).
3. Copy [`examples/any-cluster/values.yaml`](examples/any-cluster/values.yaml) and fill in your hostnames, StorageClass, trusted proxy CIDRs and GitHub App ([install guide](docs/install.md#3-write-a-values-file)).
4. Install the chart with Helm, the existing-cluster Terraform root, or rendered raw YAML ([install guide](docs/install.md#4-install-the-chart)).
5. Point your two DNS names at the Ingress address and verify HTTPS ([install guide](docs/install.md#5-configure-dns-and-verify-https)).
6. Run the runner fence probe, print the one-time owner link with [`scripts/operator-link.sh`](scripts/operator-link.sh), and claim the organization ([install guide](docs/install.md#6-check-the-runner-and-claim-the-organization)).

## Files in this folder

- [`chart/`](chart/): the Helm chart, schema, and GKE/local base value files.
- [`docs/`](docs/): step-by-step guides, runner fencing, configuration reference, operations, security and troubleshooting.
- [`examples/`](examples/): ready-to-copy values and cluster manifests for `any-cluster`, `aws-eks` and `azure-aks`.
- [`scripts/`](scripts/): [`create-secret.sh`](scripts/create-secret.sh) (generate the Secret on any cluster) and [`operator-link.sh`](scripts/operator-link.sh) (print the one-time claim link).
- [`terraform/`](terraform/): Terraform modules and roots (`existing-cluster`, `gke/cluster`, `gke/app`, `local`).
- [`local/`](local/): k3d bootstrap, smoke and teardown scripts.
- [`check.sh`](check.sh): offline contract, script, chart and Terraform validation.

## Next

- Check your cluster against [Requirements](docs/requirements.md).
- Follow [Install on any cluster](docs/install.md), or pick [Amazon EKS](docs/aws-eks.md), [Azure AKS](docs/azure-aks.md), [Google GKE](docs/google-gke.md) or [Local k3d](docs/local.md).
- Read [Runners and the fence](docs/runners.md), [Configuration](docs/configuration.md), [Operations](docs/operations.md), [Security](docs/security.md) and [Troubleshooting](docs/troubleshooting.md).
