# Install on any Kubernetes cluster

This guide is for operators deploying a codeaf organization onto any Kubernetes cluster that already meets the [requirements](requirements.md). By the end, you will have the stack running over HTTPS, a verified factory runner, and the organization claimed in WorkAF.

Run every command from the repository root. Never put secrets in a values file or your shell history.

## 1. Prepare the cluster

1. **Create a dedicated namespace.** Skip this step if you use Option B (Terraform) and let Terraform create the namespace and Secret (the default). Use one namespace per organization: Service names match Compose, so two releases cannot share a namespace.

   ```sh
   kubectl create namespace codeaf-org
   ```

2. **Check your ReadWriteOnce StorageClass.**

   ```sh
   kubectl get storageclass
   ```

   Note the class name you will put in `storageClass` (for example `gp3`, `managed-csi`, or `standard-rwo`).

3. **Install an Ingress controller that allows hour-long connections.** Skip this step if your cluster already has a maintained Ingress controller (such as AWS Load Balancer Controller on EKS or GCE Ingress on GKE).

   Do **not** install `ingress-nginx`; it was retired and archived in March 2026. Our generic example uses **Traefik** with [`examples/any-cluster/traefik-values.yaml`](../examples/any-cluster/traefik-values.yaml), which raises the `websecure` entry point `readTimeout` (default `60s`) and `idleTimeout` (default `180s`) to `3600s`. Active event streams send a keepalive every 20 seconds and can survive Traefik's defaults too, but raising both timeouts protects quiet connections and slow uploads:

   ```sh
   helm repo add traefik https://traefik.github.io/charts
   helm repo update
   helm upgrade --install traefik traefik/traefik \
     --namespace traefik --create-namespace \
     -f deploy/org/kubernetes/examples/any-cluster/traefik-values.yaml
   ```

   Check the idle timeout of any cloud load balancer sitting in front of your Ingress controller separately. Any other maintained Ingress controller that implements `networking.k8s.io/v1` Ingress works as long as it permits hour-long connections and WebSockets. Note that this chart does not yet render Gateway API (`HTTPRoute`) resources.

4. **Set up HTTPS certificates.** Skip this step if your cloud load balancer manages TLS (such as ACM on EKS or ManagedCertificates on GKE) or if you will supply your own pre-created TLS Secret.

   Install **cert-manager** (follow the [cert-manager installation docs](https://cert-manager.io/docs/installation/)), then edit the email address in [`examples/any-cluster/cluster-issuer.yaml`](../examples/any-cluster/cluster-issuer.yaml) and apply it:

   ```sh
   kubectl apply -f deploy/org/kubernetes/examples/any-cluster/cluster-issuer.yaml
   kubectl get clusterissuer letsencrypt-prod
   ```

   Wait until `READY` is `True`. Because cert-manager's ingress shim requires a unique `tls.secretName` per Ingress, this chart sets separate `expose.codeaf.tlsSecret` and `expose.relay.tlsSecret` values.

## 2. Create the Secret

Skip this step if you use Option B (Terraform) and let Terraform create the namespace and Secret (the default). If you prefer to create the namespace and Secret yourself before running Terraform, run this step and set `manage_namespace = false` and `existing_secret_name = "codeaf-org"` in Option B.

The Helm chart never creates Secrets; it reads an existing Secret named by `existingSecret` (`codeaf-org` by default). Run [`scripts/create-secret.sh`](../scripts/create-secret.sh) using **only one** of the two commands below—the script refuses to update an existing Secret, so use the second command instead of the first when you use your own GitHub App. It generates the internal keys in the exact formats the stack expects, prompts silently for `OPENROUTER_API_KEY` and `GH_TOKEN` (press Enter to leave either empty), and prints key names only:

For the shared Agent-Field App (or no GitHub App yet):

```sh
NAMESPACE=codeaf-org SECRET_NAME=codeaf-org ./deploy/org/kubernetes/scripts/create-secret.sh
```

Or, for **your own GitHub App**, run this command instead so its private key is passed through the environment without writing it to shell history:

```sh
CODEAF_GITHUB_APP_PRIVATE_KEY="$(awk '{printf "%s\n", $0}' /path/to/app.private-key.pem)" \
  NAMESPACE=codeaf-org SECRET_NAME=codeaf-org \
  ./deploy/org/kubernetes/scripts/create-secret.sh
```

To inspect which key names the script would create without touching the cluster:

```sh
./deploy/org/kubernetes/scripts/create-secret.sh --dry-run
```

Back up `CODEAF_SERVER_KEY` from the Secret after creation; losing it makes stored member credentials unreadable ([Operations](operations.md#backups-and-restore)).

## 3. Write a values file

Copy the starter values file for your platform and edit it:

- Generic cluster (Traefik + cert-manager): [`examples/any-cluster/values.yaml`](../examples/any-cluster/values.yaml)
- Amazon EKS: [`examples/aws-eks/values.yaml`](../examples/aws-eks/values.yaml)
- Azure AKS: [`examples/azure-aks/values.yaml`](../examples/azure-aks/values.yaml)

```sh
cp deploy/org/kubernetes/examples/any-cluster/values.yaml my-org-values.yaml
```

Set these fields in `my-org-values.yaml`:

1. **Image tag:** Pin `tag` to a published 12-character commit tag for any deployment you keep ([Operations](operations.md#upgrades-and-image-pinning)).
2. **Storage:** Set `storageClass` to your ReadWriteOnce StorageClass name.
3. **Hostnames:** Use `https://hostname` for `codeaf.publicUrl` and `codeaf.relayUrl` (for example `https://org.example.com` and `https://relay.example.com`), and bare host names for `expose.codeaf.host` and `expose.relay.host` (`org.example.com` and `relay.example.com`). Serve externally on port 443: `codeaf.publicUrl` must have no port and no path (the chart refuses them). Give each organization distinct host names.
4. **Trusted proxy CIDRs:** Set `codeaf.trustedProxies` to the CIDR of the proxy pods or load balancer that sets `X-Forwarded-For`, and keep `relay.env.CODEAF_RELAY_TRUST_PROXY: 'on'`.
5. **Runner placement and profiles:** Keep `runner.nodeSelector`, `runner.tolerations`, `runner.seccompProfile`, and `runner.appArmorProfile` matching your runner node pool ([Runners and the fence](runners.md)).
6. **GitHub App:** Choose one option ([operator guide](../../README.md#github-app)) and uncomment that complete `env:` block under `codeaf`:
   - **Your own GitHub App** (usual choice for a company): create and install it as described in [Advanced setup with your own GitHub App](../../README.md#advanced-setup-with-your-own-github-app), uncomment the block with `CODEAF_GITHUB_APP_ID` and `CODEAF_GITHUB_CLIENT_ID`, and put `CODEAF_GITHUB_APP_PRIVATE_KEY` in the Secret.
   - **Shared Agent-Field App**: uncomment the block with `CODEAF_GITHUB_CLIENT_ID`, `CODEAF_GITHUB_APP_SLUG`, and `CODEAF_GITHUB_APP_NAME` (the slug turns on shared App mode), and omit the App ID and private key. A GitHub organization owner installs it and selects repositories.
7. **TLS secrets:** With cert-manager, keep two distinct names (`expose.codeaf.tlsSecret: codeaf-org-tls` and `expose.relay.tlsSecret: codeaf-relay-tls`). If you already manage a shared wildcard TLS Secret yourself, remove the `cert-manager.io/cluster-issuer` annotation, clear both `expose.codeaf.tlsSecret` and `expose.relay.tlsSecret`, and set `expose.ingress.tlsSecret` to your wildcard Secret name.

## 4. Install the chart

Choose one of the three ways to install.

### Option A: Plain Helm (recommended)

```sh
helm upgrade --install codeaf-org deploy/org/kubernetes/chart \
  --namespace codeaf-org \
  -f my-org-values.yaml \
  --set existingSecret=codeaf-org \
  --wait --timeout 15m
```

### Option B: Existing-cluster Terraform root

Use `terraform/environments/existing-cluster` when you manage cluster releases with Terraform. No cloud-specific provider is required; authentication helpers in your kubeconfig must already work. Either let Terraform create the namespace and Secret (skip Steps 1.1 and 2), or create them yourself and set `manage_namespace = false` and `existing_secret_name = "codeaf-org"`.

1. Copy the example variables file, set `kubeconfig_path` and `kube_context`, and point `values_files` at the same `my-org-values.yaml` you edited in Step 3, by its absolute path (Terraform reads a relative path from the root's own folder). Keep the example's inline fields commented out: where both set a map such as `expose.ingress.annotations`, the two merge. Set `namespace`, `manage_namespace`, and `existing_secret_name` if you created the namespace and Secret yourself:

   ```sh
   cp deploy/org/kubernetes/terraform/environments/existing-cluster/terraform.tfvars.example \
      deploy/org/kubernetes/terraform/environments/existing-cluster/terraform.tfvars
   ```

   Configure a remote state backend from `backend.tf.example` before sharing state: Terraform-managed secrets are stored in state even when marked sensitive, so encrypt and restrict state storage.

2. If Terraform is generating the Secret, pass provider keys privately through `TF_VAR_provider_keys` (omit `CODEAF_GITHUB_APP_PRIVATE_KEY` when using the shared App); skip the `TF_VAR_provider_keys` export if you set `existing_secret_name`:

   ```sh
   read -rs KEY && read -rs GHT \
     && export TF_VAR_provider_keys="{OPENROUTER_API_KEY=\"$KEY\", GH_TOKEN=\"$GHT\", CODEAF_GITHUB_APP_PRIVATE_KEY=\"$(awk '{printf "%s\\n", $0}' /path/to/app.private-key.pem)\"}" \
     && unset KEY GHT
   terraform -chdir=deploy/org/kubernetes/terraform/environments/existing-cluster init
   terraform -chdir=deploy/org/kubernetes/terraform/environments/existing-cluster apply
   ```

### Option C: Raw YAML (`helm template`)

For GitOps or environments that do not run Helm in production, render plain Kubernetes manifests and apply them with `kubectl` or your GitOps controller:

```sh
helm template codeaf-org deploy/org/kubernetes/chart \
  --namespace codeaf-org \
  -f my-org-values.yaml \
  --set existingSecret=codeaf-org \
  > rendered-org.yaml

kubectl apply -n codeaf-org -f rendered-org.yaml
```

Watch the pods until every expected pod (`codeaf-0`, `relay-0`, `agentfield-0`, `runner-0`, `swe-af-0`, `pr-af-0`) is `Ready`:

```sh
kubectl get pods -n codeaf-org -w
```

If `runner-0` stays `Pending`, inspect it before Helm's `--wait` times out—the usual cause is no node labelled and tainted for runners ([Troubleshooting](troubleshooting.md#runner-0-stays-pending)):

```sh
kubectl describe pod -n codeaf-org runner-0
```

## 5. Configure DNS and verify HTTPS

1. Find the external IP or hostname of your Ingress:

   ```sh
   kubectl get ingress -n codeaf-org
   ```

2. Create a DNS record (`A` for an IP address, or `CNAME` / alias for a cloud load balancer hostname) for both `org.example.com` and `relay.example.com`.
   - On Cloudflare, use **DNS only** (grey cloud) while issuing certificates; a proxied record can block HTTP-01 validation or cloud-managed certificates.
   - No DNS access yet for a quick trial? `org.203-0-113-10.sslip.io` resolves to `203.0.113.10` with no setup (replace with your IP, using dashes for dots). Moving to your real domain later requires everyone to reconnect once.

3. If you use cert-manager, wait for both certificates to become `Ready`:

   ```sh
   kubectl get certificate -n codeaf-org
   ```

4. Confirm HTTPS and proxy trust from outside the cluster:

   ```sh
   curl -fsS https://org.example.com/v1/about
   curl -fsS https://relay.example.com/p/health
   ```

   What a good answer looks like:
   - `/v1/about` returns JSON showing `"scheme": "https"` (if it reports `"http"`, check `codeaf.trustedProxies`).
   - `/p/health` answers HTTP 200 with the relay's HTML pairing page (this confirms reachability only).

## 6. Check the runner and claim the organization

1. **Probe the runner fence.** Confirm the runner reports `"fence_mode": "full"` before running factory jobs:

   ```sh
   kubectl -n codeaf-org exec runner-0 -- sh -c \
     'CODEAF_SESSIONHOST_SECRET=$(head -c 24 /dev/urandom | base64) codeaf sessionhost probe' \
     | grep -E 'fence_mode|mount_error'
   ```

   If `fence_mode` is not `"full"`, see [Runners and the fence](runners.md) and [Troubleshooting](troubleshooting.md).

2. **Print the one-time owner link** in a private terminal:

   ```sh
   NAMESPACE=codeaf-org ./deploy/org/kubernetes/scripts/operator-link.sh
   ```

   If you use a specific context or dedicated kubeconfig, pass `KUBECONFIG` and `KUBE_CONTEXT`:

   ```sh
   KUBECONFIG=/path/to/kubeconfig KUBE_CONTEXT=my-context NAMESPACE=codeaf-org \
     ./deploy/org/kubernetes/scripts/operator-link.sh
   ```

3. **Claim the organization.** Open the printed `codeaf://factory/join?operator=true...` link in WorkAF (**Join an organization...**). You become the organization's owner; invite everyone else from **People** inside the app. (For terminal claim steps, see [docs/organizations.md](../../../../docs/organizations.md#from-a-terminal).)

   Claim the link promptly: it sits in `codeaf-0`'s logs until used, so anyone with log access can read it. If `codeaf-0` restarts before you claim, run `scripts/operator-link.sh` again for the new link.

## Next

- Verify runner fencing details in [Runners and the fence](runners.md).
- Tune resources, storage, or environment variables in [Configuration](configuration.md).
- Plan upgrades, backups and log checks in [Operations](operations.md).
- Review network policies and pod hardening in [Security](security.md).
- Hit an error? Check [Troubleshooting](troubleshooting.md).
