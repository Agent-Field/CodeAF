---
kind: added
title: Organization canvases take comment threads, an agent's command line and its reply in a thread
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: a canvas mark's writer was whatever `by` the request's shape carried. Is true now: the server names the writer from the signed-in caller, writes it over a `by` in the shape, and refuses a `by` that is not text with 422."
---

A comment on an organization canvas is a thread: a first comment, replies
(`shape.doc: "reply"`) and a resolution (`shape.doc: "resolved"`). Its other
readers are told `New Canvas comment` or `New Canvas reply` in their activity. A
resolved thread takes no more replies (409), and someone who may only comment
resolves their own thread and no one else's (403).

`factory.org_canvas_command {workstream, args, input?, files?}` runs one
`canvas` command line for the person's agent (word `org_canvas_command`), and
`doc-reply ID THREAD --text T` answers a comment in its thread with the comment
permission (word `org_canvas_reply`). Bots are refused, and `show`, `marks` and
`asset list` answer only what the person being answered is shown.

A hosted chat reads the organization's canvases through its `org_canvas` tool as
a neutral reader, never an unshared picture try. A search looks at up to 100
canvases and says `more` when it stopped there. The chat then opens only for
readers who may view every canvas it read; a canvas that was deleted asks
nothing.
