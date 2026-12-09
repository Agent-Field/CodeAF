---
kind: added
title: For you's read, Done and Remind me later marks are kept where the work lives
pr: 3063
surface: [engine, app]
invalidates: []
---

A mark is `{key, read?, done?, cleared?, snooze_until?, at}`, one per person
per item. `cleared` is the Done the person took off their Done list. Marks
nobody wrote for 90 days are forgotten, except a Done still on the Done list,
which is kept until it is taken off, and marks whose Remind me later is still
ahead. A person keeps at most 10000 marks (a write past that forgets the least
useful first, oldest first), and a read answers at most 3 MiB of them and says
`more: true` with the `at` to read on from.
`factory.org_inbox_marks {since?}` and `factory.org_inbox_marks_set {marks}`
read and write them on the organization's server (`GET` and `POST
/v1/profile/inbox-marks`); `factory.inbox_marks` and `factory.inbox_marks_set`
keep Personal's on this computer (`<home>/v3/inbox_marks.db`). All answer
`{marks, at}`. An omitted field is left as it is, an empty one clears it, and
the keeper stamps `at` inside the write's transaction, past the person's newest
mark. A read's `at` is one past the newest mark it answered (`since` again when
none), never the keeper's clock, so a write kept just after a read is not
skipped by the next. Every write that succeeds is told to every window as
`inbox_marks.changed {connection?, at}`. The word `inbox_marks` is said in hello
and in the organization's `GET /v1/features`.
