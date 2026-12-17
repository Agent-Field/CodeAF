---
kind: fixed
title: Step Run again on hosted runners clears stale unused provider quotes
pr: 3149
surface: [factory]
invalidates:
  - "Pressing Run again on a step of a hosted-runner job carrying an unused pre-#3145 ModelQuote and RetryModel used to leave the quote attached so hosted server runners kept refusing the job; a hosted step rerun now clears an unused ModelQuote (ChargedUSD == 0, Hold == \"\") and RetryModel pins on the rerun step and later phases."
---

When a step rerun (`POST /v1/jobs/{id}/steps/{sid}/rerun`) runs on a job routed to an organization's hosted runners and the job still carries an unused provider `ModelQuote` (`ChargedUSD == 0` and no `Hold`), the rerun clears that stale quote, clears `RetryModel` on the rerun step and every phase after it, and undoes any step model copied from the quote unless the person named a model in the rerun. Direct personal-runner routes, charged or held quotes, and budget-exhausted jobs keep their existing behavior unchanged.
