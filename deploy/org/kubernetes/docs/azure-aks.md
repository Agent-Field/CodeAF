# Azure AKS

This guide is for operators creating an Azure AKS cluster that meets the codeaf organization requirements and deploying the chart with Traefik and cert-manager. By the end, you will have an AKS cluster with Cilium NetworkPolicies, Azure Disk storage, and an Ubuntu 24.04 runner node pool ready for the generic install guide.

> [!NOTE]
> This guide was written from Microsoft Azure documentation and has not yet been run end to end by us. Verify each check step on your cluster—especially the runner fence probe—before inviting users.

## Prerequisites

- Azure CLI (`az`), `kubectl`, `helm`, and `python3`.
- Signed in to Azure (`az login`) with a resource group (`RG`) in your target region (`REGION`).

## 1. Create the cluster with Cilium NetworkPolicy enforcement

Default AKS clusters have no NetworkPolicy engine—all pods can talk to all pods unless you enable one at creation (or migrate later). Create the cluster with **Azure CNI powered by Cilium** (Microsoft's recommended engine; Azure NPM Linux support ends 2028-09-30 and kubenet ends 2028-03-31):

```sh
az group create --name RG --location REGION

az aks create \
  --resource-group RG \
  --name CLUSTER \
  --network-plugin azure \
  --network-plugin-mode overlay \
  --pod-cidr 192.168.0.0/16 \
  --network-dataplane cilium \
  --node-vm-size Standard_D4s_v5 \
  --node-count 1 \
  --enable-cluster-autoscaler --min-count 1 --max-count 3 \
  --generate-ssh-keys
```

Get credentials for the cluster (use a dedicated `KUBECONFIG` if you want to keep `~/.kube/config` untouched):

```sh
export KUBECONFIG="$PWD/aks.kubeconfig"
az aks get-credentials --resource-group RG --name CLUSTER --file "$KUBECONFIG"
```

Note on Cilium: in Cilium NetworkPolicies, `ipBlock` rules cannot select pod or node IPs. The chart's built-in pod-to-pod rules use `podSelector` (unaffected), and its internet egress rules exclude private ranges; keep this in mind if you write custom egress policies.

## 2. Add the Ubuntu 24.04 runner node pool

Add a dedicated user node pool for factory runners pinned to `--os-sku Ubuntu2404` (AKS Ubuntu 24.04 ships Linux 6.8 with Landlock ABI 4):

```sh
az aks nodepool add \
  --resource-group RG \
  --cluster-name CLUSTER \
  --name runner \
  --mode User \
  --os-type Linux \
  --os-sku Ubuntu2404 \
  --node-vm-size Standard_D4s_v5 \
  --node-count 1 \
  --enable-cluster-autoscaler --min-count 1 --max-count 2 \
  --labels codeaf.dev/pool=runner \
  --node-taints codeaf.dev/pool=runner:NoSchedule
```

Why pin `Ubuntu2404`:

- Plain `--os-sku Ubuntu` changes by Kubernetes version (Ubuntu 22.04 on 1.25–1.34, 24.04 on 1.35–1.37, 26.04 from 1.38); pinning `Ubuntu2404` keeps the runner pool predictable (supported through Kubernetes 1.38).
- **Ubuntu 22.04 (`Ubuntu2204`)** uses Linux 5.15 (Landlock version 1, which refuses moving or linking files across folders; not recommended; loses support 2027-06-30).
- **Azure Linux 3.0 (`AzureLinux3`)** ships Linux 6.6 with Landlock version 3 (`landlock` in its active LSM list). It is an untested alternative for runners; check it with the runner probe.

Check Landlock and AppArmor on a runner node (or confirm with the runner probe after install):

- Verify `landlock` appears in `/sys/kernel/security/lsm`.
- AKS Ubuntu 24.04 includes AppArmor 4.0.1; check whether `kernel.apparmor_restrict_unprivileged_userns` blocks mounts inside the runner probe. If it does, see the [Ubuntu 24.04 AppArmor note](runners.md#ubuntu-2404-apparmor-note). Microsoft recommends a privileged DaemonSet (targeted only at `codeaf.dev/pool=runner`) for sysctls outside AKS custom node configuration.

## 3. Check storage

AKS enables the Azure Disk CSI driver by default, and the default StorageClass matches `managed-csi` (Azure Standard SSD, `ReadWriteOnce`, provisioner `disk.csi.azure.com`):

```sh
kubectl get storageclass
```

[`examples/azure-aks/values.yaml`](../examples/azure-aks/values.yaml) sets `storageClass: managed-csi`. For higher IOPS, switch to `managed-csi-premium` or create your own StorageClass (AKS reconciles and overwrites edits to built-in StorageClasses).

## 4. Exposure: use Traefik and cert-manager

Use the generic **Traefik + cert-manager** setup from [Install on any cluster](install.md#1-prepare-the-cluster) rather than AKS's built-in HTTP add-ons:

- **Do not use the AKS application routing add-on (managed NGINX):** it is built on upstream `ingress-nginx`, which was retired in March 2026; Microsoft's critical security patches for the add-on ended in November 2026.
- **Do not use Application Gateway for Containers (AGC) with this chart yet:** AGC only supports WebSockets through Gateway API (not `networking.k8s.io/v1` Ingress, which this chart renders), and its default 60-second request timeout strictly cuts off active streams.

## 5. Install codeaf with the AKS values

Copy [`examples/azure-aks/values.yaml`](../examples/azure-aks/values.yaml) and edit your hostnames, GitHub App settings, and pinned image `tag`:

```sh
cp deploy/org/kubernetes/examples/azure-aks/values.yaml my-aks-values.yaml
```

Check `codeaf.trustedProxies` in `my-aks-values.yaml`: it defaults to `192.168.0.0/16` to match `--pod-cidr 192.168.0.0/16` above (where Traefik pods run). Update it if you chose a different pod CIDR.

Now follow [Install on any cluster](install.md) from Step 1 (namespace, Traefik, cert-manager, Secret, Helm install with `my-aks-values.yaml`, DNS, runner probe and claim).

## Next

- Continue with [Install on any cluster](install.md).
- Verify the runner fence in [Runners and the fence](runners.md).
- Review [Operations](operations.md) and [Troubleshooting](troubleshooting.md).
