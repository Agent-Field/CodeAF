---
kind: added
title: The org chart wires extra secret env vars from your own Secrets through <service>.secretEnv
pr: 3148
surface: [docs]
invalidates:
  - "The org Helm chart had no way to add a secret environment variable beyond each workload's fixed list, and a values file that set <service>.secretEnv was silently ignored while helm template exited 0. Now <service>.secretEnv renders each entry as a secretKeyRef from the Secret it names."
---

Each entry names a Secret and its key (`{NAME: {name: <Secret>, key: <data key>, optional: false}}`) and renders after
the chart's own secret variables. The chart refuses a name that is not `^[A-Z_][A-Z0-9_]*$`, an entry without a name or
key, and a name the chart already wires; values never enter values files. See `deploy/org/kubernetes/docs/configuration.md`.
