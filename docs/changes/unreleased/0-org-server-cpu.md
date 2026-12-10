---
kind: fixed
title: organization reads avoid repeated retention reads and event floor copies
pr: 0
surface: [factory]
invalidates:
  - "Organization event delivery previously loaded the complete job floor for each job tick and activity event. It now shares one floor reading within each finite delivery batch and starts fresh for the next batch."
  - "Every logged job in a floor listing previously reread output retention settings. A listing now reads those settings once and the next listing reads them afresh."
  - "Token rows previously decoded the complete token file on every access check. They now reuse an immutable decoding only while the checked file identity, change time, modification time, size and mode remain unchanged."
---

The PR number is pending; replace the zero in the filename and frontmatter when
this change is submitted.

Authorization still checks current membership, shares, roles and token state.
Token file errors fail closed, and replacement or revocation is observed without
a restart or a cache expiry delay. No authorization verdict is cached across
requests or event deliveries.
