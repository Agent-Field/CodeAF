---
kind: fixed
title: The app's organization follower relays only the replay gap as a resync, not the floor's job ticks
pr: 3067
surface: [app, factory]
invalidates:
  - "Was true: every `changed *` on a team server's event stream reached the desk as `factory.org_changed` resyncs (team, workstream and canvas with an empty id), including the floor's job ticks, which say `*` whenever more than one job file moved in one debounce window. Is true now: only the first `changed` of a stream reopened with `Last-Event-ID` (the server's replay gap) is relayed as a resync; the floor's job ticks are not relayed."
---

While jobs ran, every open organization window re-read all its lists for each job tick, about four times a
second on a factory running 60 jobs, which was about 25 requests a second from each window. Only the gap the
server could not replay now reads them again.
