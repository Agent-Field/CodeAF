---
kind: fixed
title: A hosted chat's canvas search records restricted canvases it names as sources
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: a hosted chat's canvas search recorded no source, so a reader who joined later, or lost the canvas, still read the found titles in the transcript. Is true now: every canvas a search names that not every member can view becomes a source of the chat before the title is answered."
---

A hosted chat's `org_canvas` search answers canvas titles into the model's
conversation, where the tool's output and any reply that repeats them stay.
Each canvas it names that not every member of the organization can view is
now recorded as a source of the chat first, so the canvas-source rule refuses
the chat to anyone who cannot open it, as it does for a canvas the chat read.
A canvas every member can view is not recorded, so searching open canvases
leaves the chat open to everyone.
