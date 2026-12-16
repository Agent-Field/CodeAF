---
kind: internal
title: CI runs the Kubernetes template's own checks, and their smoke unit test passes again
pr: 3132
surface: [build]
invalidates:
  - "deploy/org/kubernetes/check.sh ran in no workflow, so a chart, Terraform or smoke-script change could break it unseen (its smoke unit test had failed since #3086). The Kubernetes template workflow now runs it on pull requests and dev pushes that touch the template."
---
