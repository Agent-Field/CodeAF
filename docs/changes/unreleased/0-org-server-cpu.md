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
