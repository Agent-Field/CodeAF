---
kind: added
title: Hosted chats take files, attachments, queued messages and a model, and can be deleted
pr: 3030
surface: [engine, app, remote]
invalidates:
  - "Was true: a message sent to a hosted chat while its turn ran was refused as busy, and attachments on a hosted chat were refused. Is true now: `agents.send` with a `client_id` during a turn is kept and sent after it (hello `agents.hosted.queue`), and `attachments.add`, `attachments.remove` and `attachments` on create and send are taken, up to 16 MB a message (hello `agents.hosted.attachments`)."
  - "Was true: a hosted message's `from` was the sender's display name. Is true now: it is the sender's verified handle, or `<handle>'s bot` for a bot."
---

`agents.hosted_files {id, action}` lists, previews, uploads, saves and archives
a hosted chat's files (hello `agents.hosted_files`). `hosting.models` and
`hosting.default_model` in `agents.hosted_list`, `model` on `agents.create
{org}` and `agents.set_model` choose a hosted chat's model (hello
`agents.hosted.models`). `agents.delete` on a hosted id deletes the chat on its
server (hello `agents.hosted.delete`), and `workstream` on `agents.create
{org}` starts it already filed in a project (hello `agents.hosted.project`).

When a window comes back, the messages it still lists as waiting are checked
against the session host: one that ran leaves quietly, and one that neither ran
nor still waits is reported as an `error` entry `queue-error:<client_id>` with
its words. An older session host answers attachments `unknown_method` and a
send during a turn `busy`.
