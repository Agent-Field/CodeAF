---
kind: internal
title: Desktop reads on the factory server do their work once per request instead of once per row
pr: 3025
surface: [engine, factory, app]
invalidates:
  - "Was true: afi.glance read the whole job floor once per visible workstream, because the batching from 83fd12618e had been lost in a merge, and jobsByWorkstream had no caller. Is true now: one floor read and one membership read per glance, and Next Attention reads leases once per request."
  - "Was true: 34 registered app methods (among them org.chats.search and org.teams.rules_get) had no row in docs/design/app-v3/PROTOCOL.md. Is true now: every registered method has a row."
  - "Was true: the canvas sidecar's per-canvas lock was a sync.Mutex, so a cancelled request still waited its turn. Is true now: it is a one-slot channel, and a cancelled waiter leaves without running."
---

The app method names, reply fields and hello words are preserved. The hello line is
byte-identical to the previous code across 24 fixtures. The HTTP receipt for a saved
repository branch prefix includes the Factory identity.

Passive search, the Files listing, organization `search.all`, the upload-words
cache and identity-link lookups each do their reads once per request, and every
change has a test that counts them.
