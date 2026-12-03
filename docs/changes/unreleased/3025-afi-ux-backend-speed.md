---
kind: internal
title: Desktop reads on the factory server do their work once per request instead of once per row
pr: 3025
surface: [engine, factory, app]
invalidates:
  - "Was true: afi.glance read the whole job floor once per visible workstream, because the batching from 83fd12618e had been lost in a merge, and jobsByWorkstream had no caller. Is true now: one floor read and one membership read per glance, and Next Attention reads leases once per request."
  - "Was true: 34 registered app methods (among them org.chats.search and org.teams.rules_get) had no row in docs/design/app-v3/PROTOCOL.md. Is true now: every registered method has a row."
  - "Was true: the canvas sidecar's per-canvas lock was a sync.Mutex, so a cancelled request still waited its turn. Is true now: it is a one-slot channel, and a cancelled waiter leaves without running."
  - "Was true: the app's user-agent transport wrapper hid CloseIdleConnections from net/http, so closing the Factory client left its idle connections open. Is true now: the wrapper forwards the call to the transport it wraps."
  - "Was true: the salience law found the engine's event kinds with a regular expression that never saw the explicitly numbered kinds, so fourteen of them (EventKeepRunning through EventModelAvailability) were held to no table. Is true now: it reads them with the Go parser and each has a row recording what the rooms draw for it today; the rows and their chatOnly reasons are flagged in the test for the salience owner to confirm."
---

The app method names, reply fields and hello words are preserved. The hello line is
byte-identical to the previous code across 24 fixtures.

Passive search, the Files listing, organization `search.all`, the upload-words
cache and identity-link lookups each do their reads once per request, and every
change has a test that counts them.
