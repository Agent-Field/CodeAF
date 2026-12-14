---
kind: fixed
title: Kubernetes runners can run factory steps, on Landlock nodes with a runner seccomp profile
pr: 3103
surface: [factory, build]
invalidates:
  - "Was true: the Kubernetes chart ran every runner with RuntimeDefault seccomp and offered no way to place it, and the GKE recipe's nodes run COS, which has no Landlock; a factory step needs both Landlock and user namespaces, so every hosted job stopped at Plan, refused before any command ran. Is true: runner.seccompProfile may allow user namespaces (only the runner's), every service takes nodeSelector and tolerations, and the GKE cluster root's runner_pool adds an Ubuntu pool for runners."
---

A runner on Kubernetes can now run factory steps. The chart's
`runner.seccompProfile` may be `Unconfined` or a `Localhost` profile, so the
runner can make the user namespaces its fence needs; every other service keeps
RuntimeDefault, and the chart refuses a profile on any of them. Every service
takes `nodeSelector` and `tolerations`. The GKE cluster root's `runner_pool`
adds an Ubuntu node pool, whose kernel has Landlock, for runners only, and its
output `runner_placement` is the app root's `overrides.runner`. The Kubernetes
README's "Runners and the fence" says what a runner needs and how to check it.
