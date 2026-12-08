---
kind: fixed
title: A hosted start's first message goes only as the account it was tried as
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: `agents.create` with `org` resumed a start (an explicit `chat`, the engine's own record of it, or the server's repeat of its key) with whatever sign-in it acquired at each step, so a sign-in changed to another account between the window's look and the chat's wire sent the earlier account's draft as that account. Is true now: `agents.create` takes `caller`, the account (its handle) the start was tried as (hello `agents.hosted.caller`). The engine asks the server who its own sign-in is, with that sign-in, before it looks up or makes anything, and again whenever the wire would open with another sign-in. Another account is refused with code `conflict` and `detail {reason: \"caller_changed\"}`, and nothing is made or sent; a refreshed sign-in for the same account goes on."
---

A create that names no `caller` (an older window) is answered as before.
