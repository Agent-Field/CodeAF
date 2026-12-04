---
kind: added
title: Tool steps say where they look, what they found, what they do and what a failure means
pr: 3031
surface: [app, docs]
invalidates:
  - A turn.tool row said a step only by its label, so a client could not name the person's thing a step touched, what it found, what it did on their behalf or what a failure meant without reading tool ids and output itself.
---

`turn.tool` rows and saved tool entries carry `source`, `found`, `effect` and
`failure` beside `label`, and the turn's first acting row carries `intent`
(hello feature `turn_tool_meaning`). Each part is read from the call's own
tool, arguments and answer by fixed rules, never by a model. Every tool with
step words declares what it does for the person in one table, held by a law
test. Afi's created tasks, files, projects and automations name their
`afi.turn.undo` handle.
