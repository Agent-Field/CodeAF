---
kind: changed
title: The Kubernetes template has a cloud-neutral install guide, EKS and AKS guides, and example files
pr: 3133
surface: [docs, build]
invalidates:
  - "The Kubernetes template's README was one page built around GKE. It is now a short index with separate pages for installing on any cluster (Traefik and cert-manager), Amazon EKS, Azure AKS, Google GKE and local k3d, plus examples and `scripts/create-secret.sh` for plain Helm installs."
  - "`deploy/org/kubernetes/local/operator-link.sh` moved to `deploy/org/kubernetes/scripts/operator-link.sh` and works with any kube context."
  - "The chart accepted a `codeaf.publicUrl` with a port, and `codeaf-0` then crashed at start. It now refuses a port or path when rendering. Each exposed service can set its own `tlsSecret`, as cert-manager needs."
  - "The existing-cluster Terraform root always created namespace `codeaf-org` and its own Secret and could not read a values file. It now takes `namespace`, `manage_namespace`, `existing_secret_name` and `values_files`."
---
