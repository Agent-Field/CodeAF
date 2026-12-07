---
kind: fixed
title: A project grant that is removed or expires hands on the open tasks of whoever lost edit
pr: 3030
surface: [engine]
invalidates:
  - "Was true: once a project share had become a grant, removing that grant or letting it expire left the person's open tasks with them, though they could no longer open the project. Is true now: their open tasks in that project and in projects inside it go to the person who removed the grant, or to the project's fallback (else its steward) when it expired, handed on by the system; anyone who still has edit another way keeps theirs."
---

Each project is asked on its own, as when a share is taken away: a person who
still edits through a share, another grant to them, their team or the whole
organization, or a grant on the project around it keeps their tasks there.
The expiry sweep hands work on before it records the lapse, so a sweep that
runs again hands nothing and sends no second notice.
