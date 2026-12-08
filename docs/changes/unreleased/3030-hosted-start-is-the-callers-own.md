---
kind: fixed
title: A hosted start's local record belongs to the account that tried it
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: the engine kept each hosted start in its app file under the organization and the start's key alone, so after another account signed in on the same connection a try under that key was given the earlier account's chat, or held back by its lost create. Is true now: `agents.create` with a `client_id` reads `GET /v1/me` first and keeps the start under the organization, its address and the handle the sign-in names. Another account's try is a new start of its own; a refreshed sign-in for the same account still finds its start. A server that cannot say who is signed in leaves the start untried."
---

The server's own create keys were already the caller's own; this brings the
app's record in line.
