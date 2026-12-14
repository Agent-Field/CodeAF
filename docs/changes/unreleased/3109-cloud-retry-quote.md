---
kind: fixed
title: Try again and Send back use the runner's models and the approved job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "A retry could name a model the runner refused. The job now lists the models its eligible runners and the server allow."
  - "A returning runner could take a retry approved for another route. Only runners on the approved route can now take it."
  - "Switching runners could hide spending. Both routes now count earlier charges, and Bring back clears them from the job budget while retaining factory totals."
  - "A queued Send back could get stuck when its runner went offline. Stop step now returns the proof for a new approval and saves the request in the job notes."
  - "Hosted retries carried a per-request quote the organization's model door could not enforce. The door now applies the approved job cap even when the runner reuses an earlier grant."
---

Try again and Send back offer valid models from ready runners that support
retries. A newer slot waiting for setup no longer hides a working one.
Editing a later step keeps the approved model and route. On an organization
runner, late direct charges reduce the remaining allowance. An older call
settles against the current job budget. Organization limits still apply.
A runner calling OpenRouter directly keeps its quote.
