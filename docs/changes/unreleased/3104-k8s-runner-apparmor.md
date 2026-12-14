---
kind: fixed
title: A Kubernetes runner's AppArmor profile may allow the mounts its fence makes
pr: 3104
surface: [factory, build]
invalidates:
  - "Was true: on a node whose runtime-default AppArmor profile denies mount (GKE Ubuntu's cri-containerd.apparmor.d), a runner with Landlock and user namespaces still failed every command a factory step ran with \"jail: permission denied\", and the chart had no way to change the runner's AppArmor profile. Is true: runner.appArmorProfile may be Unconfined or a Localhost profile (only the runner's), and the GKE runner_placement output carries it."
---

The Kubernetes chart's `runner.appArmorProfile` lets a runner make the mounts
its factory-step fence needs: a private mount namespace, the job's own `/tmp`,
and covers over hidden and closed folders. Unset, the chart renders nothing and
the node's runtime default applies, as before. Every other service keeps the
runtime default, and the chart refuses a profile on any of them. The GKE
cluster root's `runner_placement` output and the Kubernetes README now include
it.
