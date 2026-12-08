---
kind: changed
title: One rule decides who reads what the whole organization spends, and it is its administrators
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: each read of organization-wide spend had its own rule, so the month's spending by person, the My space totals, the week total and the spend beside the monthly cap were the operator's alone while the Factory ledger was every administrator's. Is true now: the operator and every member named an administrator read all of them, and any other member is refused with `only the organization's administrators read what the whole organization spends` or reads only their own rows."
  - "Was true: an organization's spending by repository totalled only the repositories its reader could see. Is true now: it totals the whole organization, and what jobs the reader cannot see spent is counted as `other_usd` over `other_jobs` with no repository named."
  - "Was true: `GET /v1/phone/spend/today` in an organization totalled the jobs in the repositories its reader could read. Is true now: it carries `scope`, `all` for an administrator, whose total is the whole organization's day, and `mine` for anyone else, whose total is their own jobs."
  - "Was true: `GET /v1/spending` gave any member who could see a capped repository that repository's whole spend today (`repo_daily_spent_usd`) and today's alerts (`alerts_today`, with their `spent_usd`). Is true now: both are the administrators' only; a member reads the caps and the rest of the policy."
  - "Was true: `GET /v1/factory/spend/jobs/{job}` gave a member who started a job first every call on it, including calls on a later start by someone else, and told that someone else the job had no spend. Is true now: a member reads only the calls made on their own starts, and the page's repository, team and starter come from those calls."
---

Reading is all the rule gives: every limit, cap and the policy are still saved
by the operator alone. In the month's spending by person, a named
administrator's row about someone else's work names its project or chat only
when they could open it. The organization's `GET /v1/features` says
`org_factory_spend` where its Factory model door is on, so a window offers the
Factory ledger only on a server that has the routes.
