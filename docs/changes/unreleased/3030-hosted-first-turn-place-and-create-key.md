---
kind: fixed
title: A hosted first message is held to its project on the wire, and a hosted create is safe to retry
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: a retried hosted first message was checked against the chat's project only on the server's list, before the wire opened, and that list shows no project its reader cannot see. Is true now: an organization server that lists `org_hosted_first_turn_place` takes `GET /v1/hosted/sessions/{id}/wire?expect_project=<id>` (\"\" for none), checks the chat's filing under the lock every filing takes as the first turn-starting call passes, and refuses that call with `This chat was moved since this message was written. Nothing was sent to it.` when it is filed anywhere else. `agents.create` opens the wire that way and answers `misplaced` with the project as its sender can see it (the one asked for when the chat moved out of sight)."
  - "Was true: the record that a first message may have reached a chat on a session host that keeps no message ids lived only in the running engine, so a retry after a restart sent it again. Is true now: the engine keeps it in its app file for seven days, and `agents.create {org, chat, unconfirmed: true}` carries the window's own word for it; either way the retry sends nothing until `resend: true`."
  - "Was true: a hosted create whose answer was lost made a second chat on the next try. Is true now: an organization server that lists `org_hosted_create_key` takes `POST /v1/hosted/sessions?operation=<key>&client_id=<id>`, makes one chat per key of the signed-in caller (kept seven days), answers a repeat with that chat and `repeated: true`, and refuses the key for another project, model or first message (409). `agents.create` sends `operation` (or its `client_id`) as the key, gives a try the chat its app file says the start already made, and on an older server answers `uncertain` with `detail {reason: \"create_unconfirmed\"}` when the server's list shows a chat made since a lost try; `resend: true` then makes a new chat."
---

An organization server that lists neither word, and a session host that keeps
message ids, behave as before.
