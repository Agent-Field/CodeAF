---
kind: internal
title: Reduce idle work and repeated startup writes in the factory server
pr: 3112
surface: [factory]
invalidates:
  - "The server used to parse access tokens on every lookup. It now rereads the file and reuses parsed rows only when all the bytes match."
---

Runner heartbeats reread the lease file under the existing lock and reuse
decoded holds only when the contents match. The server still checks expiry
on each sweep.
Concurrent startup checks skip writing a job whose wait another check already repaired.
