---
kind: internal
title: Reduce idle work and repeated startup writes in the factory server
pr: 9999
surface: [factory]
invalidates:
  - "The server used to parse access tokens on every lookup. On Linux and macOS it now checks the file identity and timestamps before reusing parsed rows."
---

Runner heartbeats reuse unchanged lease records under the existing lock.
The server still checks expiry on each sweep and reads changed files immediately.
Concurrent startup checks skip writing a job whose wait another check already repaired.
