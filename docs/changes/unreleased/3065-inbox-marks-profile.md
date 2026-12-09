---
kind: fixed
title: Organization inbox marks require a signed-in profile
pr: 3065
surface: [engine, app]
invalidates:
  - "A plain organization token without a profile previously used the host's identity for inbox marks. Organization reads and writes now require a signed-in profile with a non-empty handle."
---

Both inbox-mark routes use the signed-in person's handle. Tokens without a
profile cannot read or change the host's read, Done or Remind me later state.
Signed-in desktop members keep their own marks, and solo servers keep the
owner's existing token behavior. Activity-feed identity resolution is unchanged.
