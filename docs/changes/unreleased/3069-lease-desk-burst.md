---
kind: fixed
title: Job bursts hold unavailable Stop checks without spending rounds
pr: 3069
surface: [factory, engine, docs]
invalidates:
  - "Transient publication confirmation errors previously shared a two-second budget and could fail a step or require Approve again. Requests now use a per-attempt timeout within the caller's deadline, and leased workers retry an unavailable boundary without consuming a round."
  - "A worker could return unfinished work to Backlog silently if its separate refusal report was lost. The completion now records an explanation in the job log."
---

The lease desk queues same-process callers before taking its cross-process flock,
reads the shared timeout once per expiry sweep, and leaves an authorized job row
unchanged after a publish check. The lease document and its ownership, Stop,
withdrawal and publication receipt rules are unchanged.

Publish-check timeouts, server failures, 408s and 429s hold the current boundary
with backoff while heartbeats renew the lease. Stop and lease loss end the wait,
and so do ten minutes without an answer, after which the write gives up and says
nothing was written; explicit refusals still return immediately. A return to
Backlog whose log already ends on the worker's reason for it adds no second,
generic explanation; a failure line left from an earlier step does not count. A persistent outage is explained in the job
log, and an unavailable check never enters the failed-round recovery path.

The burst benchmark seeds 150 live leases and mixes publish checks, renewals,
claim attempts and reports across 100 concurrent callers. It reports publish
latency percentiles and aggregate throughput without timing fixture setup.
