---
kind: added
title: codeaf usage reads Z.ai Team Plan seats
pr: 3079
surface: [chat]
---

`codeaf usage` now reports quota for a key that belongs to a Z.ai Team Plan
seat. Such keys have no personal plan, so codeaf finds the key's active team
seat and reads its 5-hour and weekly credit windows; the report names the
plan `team-coding-plan`. If an account has several active seats, set
`CODEAF_ZAI_ORGANIZATION` and `CODEAF_ZAI_PROJECT` to choose one. Shares are
now computed from the used and total counts when Z.ai sends them, so a
nearly unused window no longer shows as 1%.
