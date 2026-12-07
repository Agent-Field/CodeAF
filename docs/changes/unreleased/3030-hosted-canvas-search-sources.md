---
kind: fixed
title: A hosted chat's canvas search records every canvas it names as a source
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: a hosted chat's canvas search recorded no source, so a reader who joined later, or lost the canvas, still read the found titles in the transcript. Is true now: every canvas a search names becomes a source of the chat before the title is answered."
  - "Was true: a canvas every member could view when a search found it was not recorded, so after the organization's grant on it or its project ended or was removed, the chat still showed its title to readers without the canvas. Is true now: it is recorded like any other, and the chat closes to them when the grant goes."
---

A hosted chat's `org_canvas` search answers canvas titles into the model's
conversation, where the tool's output and any reply that repeats them stay.
Each canvas it names, including one matched by a frame's name, is now
recorded as a source of the chat first, so the canvas-source rule refuses the
chat to anyone who cannot open it, as it does for a canvas the chat read.
No canvas is exempt: one every member can view reaches them through a grant
to the organization on the canvas or its project, and that grant can end or
be removed. While it stands, the source asks nothing any member lacks.
