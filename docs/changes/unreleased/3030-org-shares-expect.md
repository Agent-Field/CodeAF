---
kind: fixed
title: A share save that hands an item over is held to the grant that replaced a legacy share
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: a hand-over through `PUT /v1/workstreams/{id}/shares` or `PUT /v1/canvases/{id}/shares` that took away someone's legacy share because a grant replaced it was written with no condition on that grant, so an editor who revoked the replacement in between left the person with neither. Is true now: a server and engine that say `org_shares_expect` take `expect: [{subject, grants, exact?}]` on both routes (and on `factory.org_workstream_shares` and `factory.org_canvas_shares`), checked in the same transaction as the whole save; when one no longer holds the answer is 412 and nothing is saved: no owner, share, privacy or linked change, no event and no record."
---

An entry that expects a share is refused (422): these routes set the shares
themselves. An older server refuses `expect` on a workstream and drops it on a
canvas, and an older engine drops it on both, so the desk checks the word before
any write of the Save it belongs to.
