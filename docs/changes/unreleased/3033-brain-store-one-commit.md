---
kind: changed
title: A first start makes Afi's brain store in one disk commit, and a second start no longer rewrites it
pr: 3033
surface: [app, engine]
invalidates:
  - "Was true: opening Afi's brain database ran its thirty-odd schema statements as separate autocommit statements, each a write-ahead-log commit and a disk flush, and then set application_id and user_version with two more commits on every start, so the desktop engine's first start spent most of its time before hello on that store and every later start flushed the file twice for nothing. Is true now: a file that is not yet Afi's brain is made by one transaction holding the schema and both header numbers, with the same tables, indexes and header as before, and a file that already carries both numbers does not have them written again on open. The schema still runs on every open, statement by statement, so a table a build adds reaches an older file."
  - "Was true: the first-start cost of codeaf app was thought to be the thirteen furrow spawns. Is true now: the eleven capability questions take about fifteen milliseconds together and run beside the rest of start-up; the wait before hello was the brain store, and what remains of a first start is the embedded furrow's inflate and those questions."
  - "Was true: codeaf app was thought to hold about eighteen megabytes more file-backed memory on the hello path after the Afi step-meaning merge. Is true now: that figure was the page-cache state of the binary file, since byte-identical binaries measure ten megabytes apart at different paths; no start-up code gained a table or a decode."
---

`scripts/engine-startup-probe.py --restart` now waits for the warm-up engine's clock to let go of the home before it
measures, so `--mode clock --restart` no longer finds the home held and returns at once (it reported about a
millisecond and no memory), and a clock that ends by itself is reported as an error instead of a measurement.
