# Runners and the fence

This guide is for operators configuring factory runner nodes on any Kubernetes cluster. By the end, you will know what node OS and security settings a runner needs, why runners belong on their own node pool, and how to verify the fence with the probe.

## Why runners need special nodes and profiles

A factory step's commands run inside codeaf's full fence: **Landlock, unprivileged user namespaces, and mounts inside that namespace**. The fence keeps a job's commands out of the factory's own records on the runner beside the job's worktree. When a runner can apply only part of the fence—or none of it—it refuses every step with the reason before running any command.

Three defaults on a standard Kubernetes cluster block the fence:

1. **The node's kernel must have Landlock active.** The runner requires Landlock in the kernel's active LSM list; codeaf uses whatever Landlock version the kernel offers. Avoid Landlock version 1 (Linux 5.13 to 5.18), which always refuses moving or linking a file into another folder and breaks many builds: use Landlock version 2 or newer (Linux 5.19 or newer, unless the distribution backports). We run runners on Landlock version 4 (GKE Ubuntu, Linux 6.8). Hosted chats on `sessionhost` need Landlock version 6 (Linux 6.12 or newer).
2. **The container must allow unprivileged user namespaces.** Kubernetes's `RuntimeDefault` seccomp profile blocks `unshare` and `clone` with namespace flags. Set `runner.seccompProfile` to `{type: Unconfined}`, or to a `{type: Localhost, localhostProfile: ...}` profile based on the runtime default plus those syscalls. Only the runner's profile may change; the chart refuses `seccompProfile` on any other service.
3. **The container must allow mounts inside its own namespace.** A node's runtime-default AppArmor profile can deny every mount (Ubuntu's `cri-containerd.apparmor.d` does). Set `runner.appArmorProfile` to `{type: Unconfined}`, or to a `Localhost` profile that permits the fence's mounts. Only the runner's profile may be set; the chart refuses `appArmorProfile` on any other service.

## Isolate runners on their own node pool

`Unconfined` seccomp and AppArmor widen what a step's commands can ask of the node's kernel. Keep runners on dedicated nodes so a kernel escape from a step reaches only runners and never the organization server or its keys.

Label and taint the runner node pool with `codeaf.dev/pool=runner` and `codeaf.dev/pool=runner:NoSchedule`, then configure `runner` in your values file:

```yaml
runner:
  nodeSelector:
    codeaf.dev/pool: runner
  tolerations:
    - key: codeaf.dev/pool
      operator: Equal
      value: runner
      effect: NoSchedule
  seccompProfile:
    type: Unconfined
  appArmorProfile:
    type: Unconfined
```

In Terraform `overrides` (such as `gke/app` using the cluster root's `runner_placement` output):

```hcl
overrides = {
  runner = {
    nodeSelector    = { "codeaf.dev/pool" = "runner" }
    tolerations     = [{ key = "codeaf.dev/pool", operator = "Equal", value = "runner", effect = "NoSchedule" }]
    seccompProfile  = { type = "Unconfined" }
    appArmorProfile = { type = "Unconfined" }
  }
}
```

## Node OS compatibility

Check your node OS before building the runner pool. Because distribution backports can break the upstream kernel-to-ABI table, confirm Landlock and user namespaces at runtime with the probe below.

| Cloud / environment | Node OS image | Kernel | Status for runners | Notes and checks |
| --- | --- | --- | --- | --- |
| Google GKE | Ubuntu (`UBUNTU_CONTAINERD`) | 6.8 (ABI 4) | **Tested (works)** | Works with both `Unconfined` profiles via `runner_pool` in [Google GKE](google-gke.md). |
| Google GKE | Container-Optimized OS (default) | — | **Does not work** | No Landlock; runner refuses every step. |
| Amazon EKS (1.33+) | Amazon Linux 2023 | 6.12 (1.33–1.35) / 6.18 (1.36–1.37) | **Recommended (check probe)** | Landlock compiled; SELinux is permissive by default. Active LSM list and `user.max_user_namespaces` default are unconfirmed in AWS docs—verify with `cat /sys/kernel/security/lsm`, `sysctl user.max_user_namespaces`, and the runner probe. |
| Amazon EKS (1.32) | Amazon Linux 2023 / Bottlerocket | 6.1 (ABI 2) | **Untested (check probe)** | Should meet the runner bar if Landlock is active; prefer EKS 1.33+ for the newer kernel. On Bottlerocket, `user.max_user_namespaces = 0` by default and enforcing SELinux still apply. |
| Amazon EKS (1.33+) | Ubuntu 24.04 (`Ubuntu2404`) | AWS `linux-aws` (check `uname -r`) | **Alternative (check probe)** | Confirm Landlock is active (`cat /sys/kernel/security/lsm`) and check the Ubuntu 24.04 AppArmor note below. |
| Amazon EKS (1.33+) | Bottlerocket | 6.12 / 6.18 | **Not recommended without tuning** | Landlock is active, **but `user.max_user_namespaces = 0` by default**, blocking the fence unless overridden in node user data (`[settings.kernel.sysctl]`). SELinux is enforcing and untested with the fence. |
| Azure AKS | Ubuntu 24.04 (`Ubuntu2404`) | 6.8 (ABI 4) | **Recommended (check probe)** | Pin `--os-sku Ubuntu2404`. Verify Landlock in `/sys/kernel/security/lsm` and check the Ubuntu 24.04 AppArmor note below. |
| Azure AKS | Azure Linux 3.0 (`AzureLinux3`) | 6.6 (ABI 3) | **Untested alternative (check probe)** | `landlock` is in the active LSM list (ABI 3 on kernel 6.6); check with the runner probe. |
| Azure AKS | Ubuntu 22.04 (`Ubuntu2204`) | 5.15 (ABI 1) | **Not recommended** | Landlock version 1 refuses moving or linking files across folders (and Ubuntu 22.04 loses AKS support 2027-06-30). |
| Docker Desktop (local k3d) | LinuxKit | e.g. 6.12.54-linuxkit | **Does not work for real steps** | No Landlock; local k3d runners refuse real factory steps (the scripted smoke test checks control/plan paths without running fenced commands). |

## Ubuntu 24.04 AppArmor note

Stock Ubuntu 24.04 turns on `kernel.apparmor_restrict_unprivileged_userns=1` by default. Under that setting, an `Unconfined` process that creates a user namespace is moved into the `unprivileged_userns` AppArmor profile, which denies mount operations inside the new namespace.

- On **GKE's Ubuntu node image**, runners work out of the box with the two `Unconfined` profiles (verified on our live GKE deployment).
- On **other Ubuntu 24.04 node images** (such as EKS `Ubuntu2404`, AKS `Ubuntu2404`, or bare-metal Ubuntu 24.04), check whether the restriction is active on a runner node:
  ```sh
  sysctl kernel.apparmor_restrict_unprivileged_userns
  ```
- If the runner probe below reports a mount `EACCES` error even with both `Unconfined` profiles set, disable that sysctl **on the runner nodes only** (never on the org server nodes):
  ```sh
  sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
  ```
  Persist it across node replacements with a `/etc/sysctl.d/` file in node user data (launch template on EKS) or a privileged node-setup DaemonSet targeted exclusively at `codeaf.dev/pool=runner` nodes (the Microsoft-documented way to set unsupported sysctls on AKS). This workaround is a check based on Ubuntu 24.04 documentation and has not yet been verified by us on EKS or AKS.

## Verify the runner with the probe

After `runner-0` is running, run the fence probe inside the container. A runner requires `"fence_mode": "full"` (the probe's other fields and exit code concern hosted chats, and the throwaway secret is only needed for the command to start):

```sh
kubectl -n codeaf-org exec runner-0 -- sh -c \
  'CODEAF_SESSIONHOST_SECRET=$(head -c 24 /dev/urandom | base64) codeaf sessionhost probe' \
  | grep -E 'fence_mode|mount_error'
```

What the probe checks:

- It makes `/` recursively private inside a throwaway user namespace and tries the fence's bind, `tmpfs` and read-only mounts on temporary folders.
- **Pass:** `"fence_mode": "full"` with no `mount_error`.
- **Fail:** For example `"userns": true`, `"fence_mode": "landlock"`, and `"mount_error": "mount / rprivate failed (EACCES): check AppArmor and seccomp profiles"`. Check `runner.seccompProfile`, `runner.appArmorProfile`, Landlock in `/sys/kernel/security/lsm`, and (on Ubuntu 24.04) `kernel.apparmor_restrict_unprivileged_userns`, recreate the runner pod, and re-run the probe.

## Next

- Continue with [Install on any cluster](install.md#6-check-the-runner-and-claim-the-organization).
- Need cloud-specific runner node group steps? See [Amazon EKS](aws-eks.md), [Azure AKS](azure-aks.md), or [Google GKE](google-gke.md).
- Seeing a refusal or `mount_error`? Check [Troubleshooting](troubleshooting.md).
