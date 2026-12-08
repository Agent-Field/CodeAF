---
kind: fixed
title: Hosted create keys are kept before the chat is made; shared wires hold the first message too
pr: 3030
surface: [engine, factory]
invalidates:
  - "Was true: an organization server registered a keyed hosted chat and asked the chats' host to make it before it kept the key, and only logged a key it could not write, so a create cut short there (a failed write, a lost host answer, a server that stopped) left the next try with the same key free to make a second chat. Is true now: the key's row, naming the chat id the server chose, is written pending in the transaction that registers the chat, before the host is asked; a row that cannot be written fails the create with 500 `A chat could not be started just now.` and nothing is made. A repeat of a pending key asks the host whether that chat exists: it answers it as a repeat (`repeated: true`, filed where it was asked) if it does, and makes it under the same id if it does not, so the answer may be 201 with the id an earlier try chose."
  - "Was true: a repeat of a keyed hosted create checked only view on its chat, and relayed the chat's row even when the caller could no longer open a canvas the chat read, which the chat's own read refuses. Is true now: the repeat asks the read's own rule and answers its refusal (403 with reason `source_unavailable` to whoever holds the chat, 404 to anyone who may not view it), and the key keeps its chat, so a refused repeat never makes a second one."
  - "Was true: `?expect_project=` held a first message to its project only on the chat owner's wire, so a person the chat is shared with to run it relied on their list read alone. Is true now: their wire checks where the chat is filed, under the same lock, as their first turn-starting call passes their verbs, and refuses it with `This chat was moved since this message was written. Nothing was sent to it.` when it is filed anywhere else, as `org_hosted_first_turn_place` now promises on every wire."
---

A create sent without a key, and a wire opened without `expect_project`,
behave as before.
