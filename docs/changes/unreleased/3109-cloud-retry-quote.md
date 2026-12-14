---
kind: fixed
title: Try again and Send back use the runner's models and the approved job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "Retry choices could include models the runner refused. Only ready runners with retry support and the required access count now."
  - "Hosted retries carried a quote the organization could not enforce. A new approval clears that unused quote and applies the job cap. Direct OpenRouter runners keep their quote."
  - "A returning runner could take a later step on another route. Every lease now checks the approved route. Conflicting model settings on the same machine block retry."
  - "Approval could lower the cap during a model call. It now waits for you to approve again after the call finishes."
  - "Cached model access could block a fresh run or a budget increase. Older runners also get fresh access on the next lease, and raising a job cap clears its budget refusal."
  - "Bring back could charge an old call to the fresh job. Shared services now count only the current run against the job while all runs count toward organization limits."
---

Try again and Send back keep the approved model and route across later step
edits. A replacement runner must allow the approved model. The first approval
counts charges recorded only on the job before later model calls. Stop step
restores the previous proof and keeps the cancelled round's notes and cost.
