---
kind: fixed
title: Factory retries and proof revisions honor the runner's model and the approved cap
pr: 3109
surface: [factory, engine, app, docs]
invalidates:
  - "The retry picker could offer a model that the server or runner refused. It now shows their shared choices. Local and remote runners refresh their model registration between jobs."
  - "A job grant alone cannot authorize a quoted call. The OpenRouter model door checks the saved approval and refuses ordinary calls for that job, including streams."
---

Try again and Send back keep the approved model, token and price limits.
The runner requires explicit quote support from the door. Calls on the same
quote share one balance. A server restart preserves spending and any hold
for a charge the provider has yet to confirm.
