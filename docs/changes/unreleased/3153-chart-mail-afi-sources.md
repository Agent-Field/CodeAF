---
kind: fixed
title: Invitation mail and Afi's Gmail, Calendar and Slack sources work on the Kubernetes deployment
pr: 3153
surface: [factory, build, docs]
---

The chart's `codeaf` NetworkPolicy now allows outbound SMTP on
`networkPolicy.smtpPorts` (default 587 and 465; `[]` closes it), and the six
`CODEAF_AFI_*` variables reach the pod through `chart/files/workloads.yaml`,
`scripts/create-secret.sh`, `deploy/org/compose.yaml` and `.env.example`, so
Gmail, Calendar and Slack sources can be set up instead of saying the
organization has not set them up.
