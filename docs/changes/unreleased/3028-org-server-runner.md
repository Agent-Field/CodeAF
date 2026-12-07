---
kind: added
title: An organization's own server runner takes every member's job and runs it as that member
pr: 3028
surface: [factory, docs]
invalidates:
  - "The organization stack's runner used to work only its own local queue, so jobs members created on the organization server never ran there. It now joins its server as the organization's server runner (CODEAF_ORG_RUNNER_URL) and takes any member's job."
  - "The organization stack's runner used to take GH_TOKEN. It now holds no GitHub token: a member's job reaches GitHub through the server's job git door with that member's own GitHub access."
---
The server runner registers with the runner's Factory service access under its own service identity, never a person's
sign-in, and starts its AgentField node when it registers. A person's own runner keeps its rule: that person's jobs and
unassigned work they agreed to take. A job whose starter has no GitHub access on the server waits in Needs you
(`github_access`) and asks the starter, who answers yes once they added it or no to stop.

Limits: the pinned SWE-AF and PR-AF nodes still clone and push with the stack's `GH_TOKEN`, and the runner's own steps do
not yet route their git through the job git door; jobs stay visible to whoever can read their repository.
