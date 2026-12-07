---
kind: added
title: A project's monthly receipt splits agent, chats and Factory jobs
pr: 3027
surface: [engine]
invalidates:
  - "Was true: `limits.scope_get` for a project answered one `spent_usd` for the month. Is true now: a project's receipt also carries `split {agent_usd, chats_usd, jobs_usd}`, the project agent's turns, its other receipts and its Factory jobs, which add up to `spent_usd`. The organization's and a crew's receipts have none."
---
