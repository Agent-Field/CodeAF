---
kind: fixed
title: Try again and Send back use the runner's models and the approved job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "A retry could name a model the runner refused. The job now lists the models its eligible runners and the server allow."
  - "A returning runner could take a retry approved for another route. Only runners on the approved route can now take it."
  - "Hosted retries carried a per-request quote the organization's model door could not enforce. The door now applies the approved job cap even when the runner reuses an earlier grant."
---

Try again and Send back offer valid models from ready runners that support
retries. A newer slot waiting for setup no longer hides a working one.
On an organization runner, the job budget includes earlier direct spending
plus the approved allowance. A new approval updates the runner's job budget
even after a refusal. Organization limits still apply. A runner calling
OpenRouter directly keeps its quote.
