---
kind: fixed
title: A hosted chat starts in a project only where the server files it; a failed first message names it
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: `agents.create {org, workstream}` sent `?workstream=` to any organization server, and a server older than `org_coding_chat_project` made the chat outside the project and ran its first message there. Is true now: the engine reads the server's `GET /v1/features` first and, unless it lists `org_coding_chat_project`, answers `unknown_method` and makes nothing."
  - "Was true: when `agents.create {org}` made the chat and then failed to attach to it or to send its first message (a session host older than message files, a lost acknowledgement), it answered an error without the chat, and trying again made another empty chat. Is true now: that error carries `detail {reason: \"chat_made\", agent}`, and `agents.create {org, chat, client_id}` sends the first message to that chat without making one, skipping a message the chat already holds or waits on under the same `client_id`."
---

A session host's support for message files is known only from the chat's own
welcome, after the chat is made, so that refusal still comes after the create;
the chat it names is the one to send to again.
