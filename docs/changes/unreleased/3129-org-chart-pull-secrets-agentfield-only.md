---
kind: added
title: The org Helm chart takes image pull secrets, an AgentField-only mode and per-workload secret env
pr: 3129
surface: [factory]
invalidates: []
---

`imagePullSecrets` applies to every pod; `org.enabled: false` (Terraform `org_enabled = false`) installs only the
AgentField control plane; `<workload>.secretEnv` maps extra env vars to keys of any secret. Defaults render exactly
as before.
