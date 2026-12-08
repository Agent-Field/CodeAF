---
kind: fixed
title: An access batch can expect a subject's live grants exactly, and expect or set a share on a canvas
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: an access batch's `expect` checked only that the grants it named were still there; a grant given to the same subject since did not matter, so an Undo that counted someone else's grant as already put back could land after that grant was revoked, or put back a second one after a restoration arrived. Is true now: a server and engine that say `org_access_exact` take `expect: [{subject, grants, exact: true}]`, meaning the subject's live stored grants on the item are exactly those, and a share expectation on a canvas; the batch is refused (412) when either no longer holds."
  - "Was true: a canvas's legacy shares were set only on its own shares route, so the Share sheet took out an older share a grant replaced with no condition on that grant. Is true now: on `org_access_exact` the batch takes `shares` on a canvas, allowed as that route allows it, and writes them in the transaction that checks the replacement grant still stands."
---

The new expectations are their own word because an older server refuses an
unknown field and an older engine would drop `exact` on the way: the desk
sends them only where both the engine's hello and the server's features list
`org_access_exact`, and otherwise keeps to the writes an older server can hold.
