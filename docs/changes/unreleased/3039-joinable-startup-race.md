---
kind: fixed
title: Pairing a freshly reopened home waits for startup writes instead of refusing
pr: 3039
surface: [engine, app]
invalidates: []
---

`identity.Joinable` now waits for transient SQLite startup locks (via a 5-second read-only `busy_timeout`), vanishing `ReadDir` entries, and known in-flight atomic temp files or SQLite rollback journals before refusing a pairing, while still failing closed on real local work or persistent unknown files. `codeaf app` also waits for asynchronous startup initialization (`app/crews-start` and initial `automations.db` open) before `use_code` or `request_link` checks joinability.
