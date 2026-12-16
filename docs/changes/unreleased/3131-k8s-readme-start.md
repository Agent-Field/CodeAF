---
kind: changed
title: The Kubernetes README opens with what it deploys and a GKE walkthrough that includes the runner pool
pr: 3131
surface: [docs, build]
invalidates:
  - "The Kubernetes README's GKE step-by-step left out `runner_pool` and `overrides.runner`, so runners on a fresh cluster refused every factory step, and it pointed at the shared GitHub App's published values. It now turns the runner pool on, leads with the organization's own GitHub App and passes PR-AF's `GH_TOKEN` with the model key."
---
