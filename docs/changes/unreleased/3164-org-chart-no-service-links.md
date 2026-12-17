---
kind: fixed
title: The org chart's pods no longer get Kubernetes service-link variables
pr: 3164
surface: [build]
---

The Kubernetes chart in `deploy/org` sets `enableServiceLinks: false` on every
pod. Kubernetes otherwise adds Docker-style variables for each service in the
namespace (`AGENTFIELD_PORT=tcp://<ip>:8080`, `AGENTFIELD_SERVICE_HOST`,
`CODEAF_PORT` and so on), so a factory job's commands on a hosted runner saw
them, and AgentField's own programs read `AGENTFIELD_PORT` as their port while
the factory worked on the AgentField repository. The services are reached by
name, so nothing used them.
