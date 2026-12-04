---
kind: added
title: An organization's Afi says what each step means
pr: 0
surface: [app, docs]
invalidates:
  - An organization agent's step lines carried only the step's words, so the desk could not show where a step looked, what it found, what it made (with its Undo) or what a failure meant.
---

The organization's Afi conversation step lines carry `source`, `found`,
`effect` (with `undo` and `undo_rev` for a creation), `failure` and the turn's
`intent`, read from each call by the same engine rules as the desktop's own
rows, live and in saved pages, through the engine's
`factory.org_workstream_agent` entries. The server lists `turn_tool_meaning` in
`/v1/features`.
