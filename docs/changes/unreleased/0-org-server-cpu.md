---
kind: fixed
title: organization reads avoid repeated work and request-wide exclusive locks
pr: 0
surface: [factory]
invalidates:
  - "Organization event delivery previously loaded the complete job floor for each job tick and activity event. It now shares one floor reading within each finite delivery batch and starts fresh for the next batch."
  - "Every logged job in a floor listing previously reread output retention settings. A listing now reads those settings once and the next listing reads them afresh."
  - "Every active organization request previously took the exclusive claims-desk lock to read live holds. Unexpired holds now use a file-validated read cache; due recovery still locks and persists."
  - "Runner pulls previously took the workers write lock to check the sweep rate limit, and capacity reads waited on that lock. Rate checks and capacity snapshots now avoid it."
  - "Policy revision queries and shared job file walks previously held exclusive cache locks. Revision readers now run concurrently, and callers queued during a walk share one subsequent fresh walk."
  - "Token rows previously decoded the complete token file on every access check. They now reuse an immutable decoding only while the checked file identity, change time, modification time, size and mode remain unchanged."
  - "Hot organization reads previously copied, hydrated and sorted the complete job board repeatedly. They now reuse an immutable board and indexes while the validated job files, surrounding documents and retention inputs are unchanged."
  - "Running jobs with live holds previously prevented idle-settle reuse. Unchanged holds and floor inputs now skip the sweep until a saved timer, recovery deadline or hold expiry is due."
  - "Idle runner pulls previously entered the exclusive spending-policy lock before discovering there was no eligible work. A shared-board eligibility check now precedes locked reservation."
  - "Workstream database reads previously shared a two-connection rollback-journal pool. WAL now permits a bounded 16-to-64-connection reader pool alongside the serialized writer."
  - "Bursts of queue, job and workstream requests previously built responses without a concurrency bound. FIFO admission now limits those finite requests to NumCPU before taking handler locks."
---

The PR number is pending; replace the zero in the filename and frontmatter when
this change is submitted.

Authorization still checks current membership, shares, roles and token state.
Token file errors fail closed, and replacement or revocation is observed without
a restart or a cache expiry delay. No authorization verdict is cached across
requests or event deliveries.

Claims reads preserve current runner timeout and asleep expiry rules. Policy
readers preserve independent copies and corrupt-row fallback. Each shared listing
still applies its own retention and tier hydration. Token cache hits and member
session checks also avoid exclusive locks around ordinary file reads. No commands,
limits, authorization rules or visible wording change.

The shared board keeps ordinary listing and local-seam copy semantics. Server
readers reuse job indexes, workstream grouping/counts, queue order, recorded
pipeline statistics, week spend, floor signatures and validated document
revisions. Current visibility is evaluated before selecting retained derived
facts; at most 256 visible selections are retained for a board and calendar day.
Author lookup, source facts, retention expiry and membership changes remain live.

An unchanged running floor now skips settlement while its holds and deadlines
remain valid; expiry still reaps and settles on the next request. An idle pull
checks eligibility before spending-policy locking, and reservation still rechecks
policy, current spend, machine capacity and the job under the existing locks.
The workstream database enables WAL and retains between 16 and 64 connections
(`min(64, max(16, 2*NumCPU))`); grants are read afresh. FIFO request admission
bounds simultaneous finite board reads without holding caller locks while waiting.
No profiling listener or profiling hook is added.
