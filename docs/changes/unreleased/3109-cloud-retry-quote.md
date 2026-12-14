---
kind: fixed
title: Factory retries and proof revisions honor the runner's model and the approved cap
pr: 3109
surface: [factory, engine, app, docs]
invalidates:
  - "The retry picker could offer a model that the server or runner refused. It now shows their shared choices. With no eligible runner the picker is empty and the server refuses both estimation and approval."
  - "A job grant alone cannot authorize a quoted call. The OpenRouter model door checks the saved approval and refuses ordinary calls for that job, including streams."
---

Try again and Send back keep the approved model, token and price limits.
The server assigns hosted quotes only to runners that announce openrouter-v2.
A runner whose pin changed during a poll returns incompatible work to the
queue before starting. Older runners can still take ordinary jobs.

The door uses the same bounded request for job and organization limits,
even after a catalog price change. Floating aliases use their target's
price listing. Refusals before dispatch and unsent cancellations leave no
charge. A late receipt within the ceiling clears the hold. Restarts keep
settled spending, unresolved charges and overruns.
