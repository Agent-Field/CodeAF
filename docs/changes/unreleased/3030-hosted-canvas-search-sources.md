---
kind: fixed
title: A hosted chat's canvas search records every canvas it names as a source
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: a hosted chat's canvas search recorded no source, so a reader who joined later, or lost the canvas, still read the found titles in the transcript. Is true now: every canvas a search names becomes a source of the chat before the title is answered."
  - "Was true: a canvas every member could view when a search found it was not recorded, so after the organization's grant on it or its project ended or was removed, the chat still showed its title to readers without the canvas. Is true now: it is recorded like any other, and the chat closes to them when the grant goes."
  - "Was true: a canvas read or search whose canvas closed to a reader while it ran was refused, yet still recorded the canvas as a source, so the chat closed to readers it had never given the canvas to. Is true now: the last check and the record are one step under the lock sharing changes take, and a refusal records nothing."
  - "Was true: a hosted chat's canvas asset request recorded the canvas as a source before it found the asset or opened its file, so an asset the chat was never sent (one that does not exist, one hidden from the chat, one whose file cannot be opened) still closed the chat to readers who later lost the canvas, and an unreadable file's error named its path on the server. Is true now: the asset is found and opened first, its canvas is recorded at the last check before any byte is sent, an undelivered asset records nothing, and the error names no path."
---

A hosted chat's `org_canvas` search answers canvas titles into the model's
conversation, where the tool's output and any reply that repeats them stay.
Each canvas it names, including one matched by a frame's name, is now
recorded as a source of the chat first, so the canvas-source rule refuses the
chat to anyone who cannot open it, as it does for a canvas the chat read.
No canvas is exempt: one every member can view reaches them through a grant
to the organization on the canvas or its project, and that grant can end or
be removed. While it stands, the source asks nothing any member lacks.

The last access check and the recording of the sources happen together,
under the same lock as grant, share and canvas changes, against the chat's
current audience. A read or search refused at that check records nothing and
leaves the chat open to whoever could read it before; one that is answered
has its sources recorded first.

A canvas asset follows the same order: the asset is found for the chat's
viewer and its file opened before its canvas is recorded, and nothing of it
is sent until the canvas is. An asset that is missing, hidden from the chat
or cannot be opened is refused without recording anything.
