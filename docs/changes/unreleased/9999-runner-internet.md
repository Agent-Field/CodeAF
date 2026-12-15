---
kind: changed
title: Kubernetes runners may reach the public internet on 443/80, so a job can fetch packages and run its tests
pr: 9999
surface: [factory, build, docs]
invalidates:
  - "The Kubernetes chart's runners reached only DNS, codeaf and AgentField, so a factory job on a fresh runner could not download Go modules (or npm, PyPI, crates) and its test and proof stages timed out. Runners now reach the public internet on TCP 443/80 (private ranges and metadata still excluded); `networkPolicy.runnerInternet=false` seals them again. Site allowlists and traffic logs belong in the cloud provider's firewall for the runner node pool."
---
