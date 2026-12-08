---
kind: fixed
title: Rewind points show each turn's real time, and an undo keeps the times turns were said
pr: 3062
surface: [engine, chat]
invalidates:
  - "Was true: a turn whose message carried a skills block, a plan digest or a mention's digest, and every steer, read back with the zero time in the rewind points until the conversation was resumed. Is true now: those turns carry the instant they were written from the moment they are recorded."
  - "Was true: undoing a rewind re-journaled the restored turns stamped with the time of the undo, so they read as just said, live and after a resume. Is true now: each restored line keeps the instant it was first written."
  - "Was true: after a script call a rewind point's entry index counted rows without the journal and named an earlier row. Is true now: it counts rows the way the transcript shapes them."
---
A /compact still stamps the turns it keeps with the compaction time.
