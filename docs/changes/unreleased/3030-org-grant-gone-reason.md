---
kind: fixed
title: A grant removal that finds no grant says so, apart from an item the caller can no longer reach
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: `DELETE /v1/resources/{kind}/{id}/grants/{grant}` answered the same 404 whether the grant was not on the item (another removal took it) or the caller could no longer view the item at all, so a client that read every `not_found` as the removal done could report a change that never landed. Is true now: when the item was found and the caller reaches it but the grant is not on it, the 404 carries `reason: \"grant_gone\"`, and the engine passes it on as `not_found` with `detail.reason: \"grant_gone\"`; the item's own 404 carries no such reason and its `not_found` no detail."
---

Only `grant_gone` tells a client the grant is gone. A plain `not_found` on a
removal says nothing about the grant, so the desk treats it as unverified, as it
does against a server from before the reason.
