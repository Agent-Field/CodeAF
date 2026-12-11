---
kind: added
title: Deploy a codeaf organization on Kubernetes with Helm and Terraform, locally or on GKE
pr: 3085
surface: [build, docs, factory]
invalidates:
  - Organization deployment previously offered Compose and Railway recipes; Kubernetes now has a guarded Terraform and Helm path.
---

The chart isolates published-image services with persistent homes, compose-named
Services, optional stubs, probes, resource bounds and NetworkPolicies. Unsafe
singleton replicas fail rendering; runner identities come from their pod names.
SWE-AF scaling requires explicit opt-in and AgentField node-instance support.
Hosted chats remain off unless the cluster can provide UID switching and fencing.

Local scripts reuse setup.sh's secret generator and a dedicated kubeconfig, run the
existing smoke sections through kubectl, and replace every pod before checking
persistence. The smoke probe accepts the runner's configured node identity while
preserving its Compose default.

Separate GKE cluster/app roots prevent provider initialization against a cluster
created in the same apply. Organization ownership, machine and node-count guards,
optional billing alerts and deletion protection bound deployment choices. Budgets
are alerts, not spending caps. An existing-cluster root supports other providers.
Proven on a real GKE cluster: the full smoke (a factory job through SWE-AF, the
relay, a restart of every pod) and a 200-person stress run pass. NetworkPolicies let
DNS reach any resolver, since GKE's default node-local DNS cache answers on the node.
An operator with Editor can build the cluster (manage_node_iam = false) and hand the
one node-role grant to a project admin. Reserved addresses let DNS be set before the
app exists, daily Backup for GKE is optional, and the guide walks from an empty
project to the owner link step by step.
