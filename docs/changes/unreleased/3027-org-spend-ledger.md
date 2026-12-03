---
kind: added
title: factory.org_spend_ledger reads the organization's month by person and job
pr: 3027
surface: [engine]
invalidates:
  - "Was true: an organization's spending could be read only as totals (by model, by repository, each person's space) and this computer's own ledger; nothing said who in the organization spent what or on which job. Is true now: `factory.org_spend_ledger {month?}` (hello `org_spend_ledger`) answers the month's rows with their person, kind (agent, chat, job), project and job, and totals by person and by job. The operator reads everyone's rows; anyone else, administrators too, only their own, and a person's space never names its project, chat or job."
---
