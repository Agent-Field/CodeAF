# Configuration reference

This reference is for operators customizing the Helm chart values, the organization Secret, or the Terraform `org-release` module inputs. By the end, you will know every supported chart setting, where secrets belong, and how `overrides` merges in Terraform.

## How values merge

Helm merges your `-f` files on top of [`chart/values.yaml`](../chart/values.yaml).

In Terraform, [`terraform/modules/org-release`](../terraform/modules/org-release/main.tf) merges layers in this order (later wins):

1. `values_file` (for example `chart/values.yaml`, `chart/values-gke.yaml`, or `chart/values-local.yaml`).
2. `overrides` (non-secret structured map).
3. `additional_values` (list of non-secret YAML strings).
4. `existingSecret` and `chartRevision` (always supplied last by the module).

The `local`, `existing-cluster`, and `gke/app` Terraform roots all expose an `overrides` variable for options such as a pinned image tag, per-image references, runner placement, GitHub App environment variables, and per-service resources.

## Chart values

| Value | Default / meaning |
| --- | --- |
| `registry`, `tag` | `agentfield`, `dev`, matching `deploy/org/images.env`. Pin a published **12-character commit tag** for deployments you keep. |
| `images` | Full image reference per image (`codeaf`, `agentfield`, `swe-af`, `pr-af`, `modelstub`, `gitstub`), overriding `registry`/`tag`. Server, runner, relay, and sessionhost share the `codeaf` image. |
| `pullPolicy` | `IfNotPresent`; use `Always` only when deliberately following mutable `dev`. |
| `existingSecret` | Name of one pre-created Secret, default `codeaf-org`. The chart never creates Secrets. |
| `storageClass`, `persistence.size` | Empty (cluster default) / `5Gi` per stateful pod. Local uses `1Gi` with `local-path`; GKE uses `standard-rwo`. Existing PVCs are never migrated when changed. |
| `resources` | Default requests `50m` / `96Mi`, limits `2` CPU / `1Gi` (local: `25m` / `64Mi`, `2` CPU / `768Mi`). |
| `<service>.resources` | Optional per-service CPU/memory `requests` and `limits` override (`codeaf`, `agentfield`, `relay`, `runner`, `sweAf`, `prAf`, `sessionhost`, `stub`). |
| `<service>.storageSize` | Optional per-service PVC size override for StatefulSets (for example `codeaf.storageSize: 20Gi`), replacing `persistence.size` on new claims. |
| `codeaf.publicUrl` | Public HTTPS URL (`https://<host>`, no port and no path, served on 443); its host sets `CODEAF_PUBLIC_DOMAIN`. The chart refuses a port, path, or non-HTTPS scheme. Empty locally. |
| `codeaf.orgName`, `codeaf.relayUrl`, `codeaf.trustedProxies` | Organization display name, public relay URL (with scheme and its own hostname—never a path prefix), and comma-separated proxy CIDRs for `X-Forwarded-For`. |
| `<service>.env` | Non-secret Compose environment overrides. YAML keys are `sweAf` and `prAf`; all other service names match their pod names. Dedicated values above take precedence where provided. Secret-like names (`*_KEY`, `*_TOKEN`, `*_SECRET`, `*_PASSWORD`) are rejected here. |
| `<service>.secretEnv` | Optional map of extra secret environment variables, wired from your own Secrets: `{SOME_NAME: {name: <Secret>, key: <data key>, optional: false}}`. Each entry renders a `secretKeyRef` after the chart's own secret variables. Names must match `^[A-Z_][A-Z0-9_]*$` and may not repeat a variable the chart already wires; both are errors. |
| `agentfield.config` | Non-secret YAML mounted at `/etc/agentfield/agentfield.yaml`. Storage remains local SQLite/Bolt; this recipe does not deploy PostgreSQL. |
| `<service>.replicas` | `1` by default. Five singleton services (`codeaf`, `agentfield`, `relay`, `sessionhost`, `prAf`) refuse values above `1`. Runners get distinct pod-derived IDs and PVCs. |
| `sweAf.multiInstance` | `false`. Multiple `sweAf` replicas require explicit `true` **and** an AgentField control plane with node instances; otherwise a second `swe-planner` replaces the first node link. |
| `sweAf.gomaxprocs`, `sweAf.maxConcurrent` | `2` and `2`; sets `GOMAXPROCS` and `AFORGE_MAX_CONCURRENT` to bound runtime work. <!-- legacy-name: upstream runtime identifier. --> The former doubled builds per container in stress tests. |
| `sessionhost.enabled` | `false`. Turn on only on a cluster whose nodes pass the sessionhost fencing probe ([Security](security.md#hosted-chats-and-sessionhost)). |
| `runner.seccompProfile` | `{type: RuntimeDefault}`. Runners refuse every factory step until nodes have Landlock and this is `{type: Unconfined}` or `{type: Localhost, localhostProfile: ...}` allowing user namespaces. Only the runner's profile may change ([Runners and the fence](runners.md)). |
| `runner.appArmorProfile` | Unset (node runtime default). Set `{type: Unconfined}` or a `Localhost` profile on nodes whose runtime-default AppArmor denies mounts (such as Ubuntu's `cri-containerd.apparmor.d`), or every step's commands fail with `"jail: permission denied"`. Only the runner's profile may be set. |
| `<service>.nodeSelector`, `<service>.tolerations` | Empty. Place a service on a specific node pool (such as runners on `codeaf.dev/pool=runner`). `stub` places both `modelstub` and `gitstub`. |
| `stub.enabled`, `stub.git.enabled` | `false` / `false`. Turns on the scripted model stub (and optional git stub, which requires `GITSTUB_TOKEN` in the Secret). Stub endpoints and models override production settings and spend nothing. |
| `networkPolicy.enabled`, `networkPolicy.extraPrivateCidrs` | `true`, `[]`. Add non-RFC1918 Pod, Service, or private CIDRs to internet egress exclusions ([Security](security.md#networkpolicies)). |
| `networkPolicy.runnerInternet` | `true`. Allows runners TCP 443 and 80 to the public internet so jobs can fetch packages and run tests. `false` seals runners to DNS, `codeaf`, and `agentfield`. |
| `networkPolicy.smtpPorts` | `[587, 465]`. TCP ports the `codeaf` pod may reach on the public internet for outbound invitation mail (same private-range exclusions as the other internet egress). `[]` removes the rule. |
| `expose.type` | `none`, `nodePort`, `loadBalancer`, or `ingress`. No public exposure by default. |
| `expose.codeaf`, `expose.relay`, `expose.agentfield` | Each accepts `enabled`, per-service `type`, `nodePort`, `host`, `tlsSecret`, and `annotations`. Per-service `annotations` (merged on top of `expose.ingress.annotations`) can select cert-manager or Google-managed certificates per Ingress. `agentfield` exposure defaults `false` (Compose publishes it for operators on loopback). |
| `expose.<service>.tlsSecret` | Per-service TLS Secret name for that service's Ingress. Overrides `expose.ingress.tlsSecret`. Use distinct secret names with cert-manager so each Ingress owns its own Certificate. |
| `expose.ingress` | `className`, shared `annotations` (merged onto every enabled Ingress before per-service annotations), and shared `tlsSecret` fallback. GKE `networking.gke.io/managed-certificates` annotations also render `ManagedCertificate` and `BackendConfig` resources. |

## Secret keys

Secrets use the same variable names as Compose's `.env`. Never put secret values in Helm values files or `overrides`.
Extra secret environment variables come from your own Secrets through `<service>.secretEnv`, which names a Secret and its key; their values never enter values files or `overrides`.

- **Required generated keys** (created by [`scripts/create-secret.sh`](../scripts/create-secret.sh) or `modules/org-release`):
  - `AGENTFIELD_API_KEY` (64 hex characters)
  - `CODEAF_SERVER_KEY` (64 hex characters; seals stored member credentials—back it up)
  - `CODEAF_HOSTED_SECRET` (64 hex characters; shared between `codeaf` and `sessionhost`)
  - `CODEAF_FACTORY_TOKEN` (64 hex characters)
  - `CODEAF_FACTORY_RUNNER_MODEL_TOKEN`, `CODEAF_FACTORY_SWEAF_MODEL_TOKEN`, `CODEAF_FACTORY_PRAF_MODEL_TOKEN` (`cfs_` + 64 hex characters; each Factory service's model-door token)
  - `GITSTUB_TOKEN` (64 hex characters, derived from `CODEAF_FACTORY_TOKEN` for optional `gitstub` tests)
- **Optional provider keys:** `OPENROUTER_API_KEY`, `GH_TOKEN`, `CODEAF_GITHUB_APP_PRIVATE_KEY`, `CODEAF_FACTORY_MODEL_KEY`, `CODEAF_HOSTED_MODEL_KEY`, and `CODEAF_SMTP_URL`.

Only `codeaf` holds real model provider keys. `runner`, `swe-af`, and `pr-af` receive only their own Factory model-door token (`cfs_...`), and `sessionhost` receives only `CODEAF_HOSTED_SECRET`. In stub mode (`stub.enabled: true`), the model door uses `CODEAF_FACTORY_RUNNER_MODEL_TOKEN` as its dummy upstream key, never a real provider key.

## Terraform module inputs

### `terraform/modules/org-release`

| Input | Default | Purpose |
| --- | --- | --- |
| `values_file` | *(required)* | Path to base Helm values file. |
| `namespace` | `"codeaf-org"` | Target namespace for the release. |
| `manage_namespace` | `true` | Creates the namespace; set `false` when bootstrapped externally (as in `local/up.sh`). |
| `existing_secret_name` | `""` | Use a pre-created Secret instead of letting Terraform generate one in state. |
| `provider_keys` | `{}` | Sensitive map of optional provider credentials merged into the Terraform-managed Secret. |
| `overrides` | `{}` | Non-secret Helm values merged after `values_file`. |
| `additional_values` | `[]` | Extra non-secret YAML strings merged after `overrides`. |
| `public_urls` | `{}` | Map echoed back as the `urls` output. |

### `terraform/environments/existing-cluster`

Wraps `org-release` with `kubeconfig_path`, `kube_context`, optional `namespace` (default `"codeaf-org"`), `manage_namespace` (default `true`), `existing_secret_name` (default `""`), `values_files` (list of Helm values file paths merged into `additional_values` before `overrides`), `storage_class`, `public_url`, `relay_url`, `trusted_proxies`, `expose`, `overrides`, and sensitive `provider_keys`.

Example `overrides` pinning images and sizing `codeaf`:

```hcl
overrides = {
  tag = "0123456789ab"
  codeaf = {
    storageSize = "20Gi"
    resources = {
      requests = { cpu = "100m", memory = "256Mi" }
      limits   = { cpu = "2", memory = "2Gi" }
    }
  }
}
```

## Next

- Apply these settings in [Install on any cluster](install.md).
- Plan upgrades, backups and teardown in [Operations](operations.md).
- Review security guarantees and network policies in [Security](security.md).
