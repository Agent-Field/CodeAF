---
kind: fixed
title: Try again and Send back use the runner's models and the approved job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "A retry could name a model the runner refused. The job now lists the models its eligible runners and the server allow."
  - "Hosted retries carried a per-request quote the organization's model door could not enforce. The door now applies the approved job cap even when the runner reuses an earlier grant."
---

Try again and Send back still require an estimate and approval. On an
organization runner, the job budget becomes the amount already spent plus
the approved allowance. A runner calling OpenRouter directly keeps its quote.
