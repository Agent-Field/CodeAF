---
kind: fixed
title: Factory retries and proof revisions honor the runner's model and the approved cap
pr: 3109
surface: [factory, engine, app, docs]
invalidates:
  - "Factory could quote a model that a one-model runner would refuse. Job details now list the runner's choices and approval checks them again."
  - "Quoted calls used to stop at the organization model door. An OpenRouter-backed door can now enforce the quote alongside organization spending limits."
---

Try again and Send back keep the approved model, token and price limits.
The runner requires explicit support from the door and stops spending on a
quote if the provider does not confirm the charge.
