---
kind: changed
title: Afi never answers in its own name when it can't, a thanks gets its 👍, and shell calls are not results
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: when Afi's answer to a channel post or thread reply failed, the engine posted \"Afi can't answer that well right now.\" as Afi's message. Is true now: nothing is posted in Afi's name; the result carries `unanswered` (the reason) beside the message kept, and `retry: true` answers your last message again without keeping it twice."
  - "Was true: an automation's workspace tool calls (bash, read, edit, …) counted as acting results, so they showed as \"handled quietly\" lines. Is true now: they are not results."
  - "Was true: Afi's glance counted any task in progress as Running and any task with an Ask as Needs you. Is true now: Running is a machine doer's or a live run's task, and Needs you is an Ask that is yours."
---

`afi.channel.post` and `afi.message.reply` answer `{messages, unanswered?}`.
A message that only thanks or acknowledges ("ok thanks") gets Afi's 👍 on it
with no model call; a model answer of only 👍 is kept as that reaction.
