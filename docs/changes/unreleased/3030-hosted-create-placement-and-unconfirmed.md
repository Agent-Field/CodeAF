---
kind: fixed
title: A hosted chat's first message waits for the right project, and an unsure send is never repeated
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: `agents.create {org, workstream}` attached to the made chat and sent its first message whatever project the organization's server answered, so a server that answered no project or another one ran the message outside the project. Is true now: such a create answers `conflict` with `detail {reason: \"chat_made\", agent, misplaced: true, workstream?}` and attaches and sends nothing."
  - "Was true: `agents.create {org, chat}` dropped the project and checked only the chat's organization. Is true now: it carries `workstream`, the project the first try asked for, checks it against the chat's filing on the server's list before attaching, and answers `misplaced` with nothing sent when they differ."
  - "Was true: on a session host that keeps no message ids, a first message whose answer was lost was sent again by the next `agents.create {org, chat}`, because the missing id read as a failed send. Is true now: that failure carries `unconfirmed: true`; a retry reads the chat first, sends nothing it already shows, answers `uncertain` with `unconfirmed` when it can't tell, and sends again only with `resend: true`."
---

A refusal the chat's computer answered is still a plain made chat, and the
retry sends the message; a host that keeps message ids still finds a message it
took by its `client_id` and sends nothing.
