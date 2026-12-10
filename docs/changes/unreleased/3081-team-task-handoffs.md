---
kind: changed
title: Scope team task handoffs and apply reviewed Canvas edits at the expected revision
pr: 3081
surface: [app, engine, factory]
invalidates:
  - "An assignee had no direct way to open their linked runner chat from a person-assigned organization task. Eligible assignees can now open or resume the linked chat from the task."
  - "Organization Canvas edits could apply without a revision precondition. The checked operation now validates the reviewed revision atomically with the edit."
---

Eligible assignees can reuse existing task-linked runner chats. Organization
invite links and team membership notifications make it easier to reach the
project from the handoff.

Private task Afi turns fetch currently shared project documents at dispatch.
The injected excerpts stay out of retained reasoning, and retries check access
again. Checked organization Canvas edits require the expected revision and
the matching Canvas sidecar. A stale edit is rejected without changing the
canvas.
