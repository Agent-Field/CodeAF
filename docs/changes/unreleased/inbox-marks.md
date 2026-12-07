---
kind: added
title: For you's read, Done and Remind me later marks are kept where the work lives
surface: [engine, app]
invalidates: []
---

A mark is `{key, read?, done?, snooze_until?, at}`, one per person per item.
`factory.org_inbox_marks {since?}` and `factory.org_inbox_marks_set {marks}`
read and write them on the organization's server (`GET` and `POST
/v1/profile/inbox-marks`); `factory.inbox_marks` and `factory.inbox_marks_set`
keep Personal's on this computer (`<home>/v3/inbox_marks.db`). All answer
`{marks, at}`. An omitted field is left as it is, an empty one clears it, and
the keeper stamps `at`. Every write that succeeds is told to every window as
`inbox_marks.changed {connection?, at}`. The word `inbox_marks` is said in hello
and in the organization's `GET /v1/features`.
