---
kind: fixed
title: Try again and Send back use the runner's models and the approved job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "Retry choices could include models the runner refused. Only ready runners with retry support and the required access count now."
  - "Hosted retries carried a quote the organization could not enforce. Its model door now applies the approved job cap. Direct OpenRouter runners keep their quote."
  - "A returning runner could take a later step on another route. Every lease now checks the approved route. Conflicting model settings on the same machine block retry."
  - "Approval could lower the cap during a model call. It now waits for you to approve again after the call finishes."
  - "Expired or capped model access could block a fresh run. Try again, Send back and Bring back now clear it so the runner registers under current limits."
  - "Bring back could charge an old call to the fresh job. The charge stays with its original run and still counts toward organization limits."
---

Try again and Send back keep the approved model and route across later step
edits. Stop step returns a queued or handed-back proof to review with its
notes and spending intact. An older refusal cannot pause a refreshed budget.
