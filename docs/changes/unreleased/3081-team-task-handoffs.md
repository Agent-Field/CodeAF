---
kind: changed
title: Scope team task handoffs and apply reviewed Canvas edits at the expected revision
pr: 3081
surface: [app, engine, factory]
invalidates:
  - "An assignee had no direct way to open their linked runner chat from a person-assigned organization task. Eligible assignees can now open or resume the linked chat from the task."
  - "Organization Canvas edits could apply without a revision precondition. The checked operation now validates the reviewed revision atomically with the edit."
---

Eligible assignees resume their task-linked runner chat on the same computer.
On another connected computer, they get a usable chat while the first chat and
its history remain available. Organization invite links and team membership
notifications make it easier to reach the project from the handoff.

Private task Afi turns fetch currently shared project documents at dispatch.
Automatically attached excerpts also stay out of retained reasoning and local
provider body logs on organization task runs and runner chats. Changing page
read restrictions separates earlier task context from the next run. Checked
organization Canvas edits require an explicit expected revision and the matching
Canvas sidecar. A stale edit is rejected without changing the canvas so it can
be reviewed again.
