---
kind: fixed
title: Try again on hosted runners spends inside the job's own budget with no quote
pr: 3145
surface: [factory, docs]
invalidates:
  - "Try again on an organization's hosted runner used to attach a direct OpenRouter ModelQuote and retry-model pin, which failed immediately with ErrQuoteUnsupported or a one-model conflict; hosted Try again now requeues the failed step with no ModelQuote on the runner's one model inside the job's own budget enforced by the model door."
  - "Send back on a landed proof used to be offered on hosted runners too; hosted Send back is now refused with a clear message while direct OpenRouter runners keep quoted Try again and Send back unchanged."
---

Hosted Try again checks the job's remaining budget conservatively against both the job's books and the model door's ledger, refuses with budget-raise guidance when no room is left, clears legacy pre-upgrade stale quotes (both failed and queued) on a fresh Try again, keeps Start now chat handoffs runnable on hosted runners inside the job's budget with no provider quote (including while a registered organization runner is momentarily asleep or offline; if the owner's personal runner wakes up and pulls it first, spending remains capped by the job's ordinary budget watch), and syncs live door grants from the job's current stored budget when the budget is raised or a retry is admitted.
