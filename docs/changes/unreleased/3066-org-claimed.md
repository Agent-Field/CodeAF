---
kind: added
title: An organization's about says whether it is claimed, and the app's connection says unclaimed
pr: 3066
surface: [factory, app]
invalidates:
  - "The access check's link detail joined its facts with a middle dot (\"Link for one person · expires 10 Dec\"); it now joins them with commas (\"Link for one person, expires 10 Dec\")."
  - "The password-reset detail ended \" · expires 15:04\"; it now ends \"(the link expires at 15:04)\"."
---

A freshly deployed organization has no account until its operator link is used. The app could not tell that
apart from being signed out, so it offered sign-in ways that cannot work there. `GET /v1/about` on a team
server now carries `claimed`, and the app's factory connection carries `unclaimed`.
