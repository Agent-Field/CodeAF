---
kind: added
title: Show Z.ai plan quota with codeaf usage and default the Coding Plan to GLM-5.4
pr: 3075
surface: [chat, engine]
invalidates:
  - "New Z.ai Coding Plan connections started on GLM-5.3 and listed four model IDs. The plan now starts on GLM-5.4 and lists GLM-5.4, GLM-5.3-Flash, and GLM-5.3."
  - "Unset small-work and reflex tiers followed the active conversation model. When the active model uses the Z.ai Coding Plan, these tiers now default to GLM-5.3-Flash."
---

Use `codeaf usage` to see quota limits and reset times for your connected Z.ai
Coding Plan. Use `--json` for a machine-readable report. Automatic crew seats
use GLM-5.4 when routed through the plan and allowed. Compaction summaries
normally use GLM-5.3-Flash on the same plan connection. On the plan,
`codeaf do --cheap` defaults all three task seats to GLM-5.3-Flash.
