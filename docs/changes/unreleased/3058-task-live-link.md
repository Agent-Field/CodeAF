---
kind: added
title: A task a chat takes up itself is tied to the chat's turn and steered from the task
pr: 3058
surface: [factory]
invalidates:
  - "Was true: on an organization server, a task that a person's chat or Afi conversation marked running from its own turn said running with nothing behind it; its work read was empty, a steer from the task answered 409 idle, and Start began a second run. Is true now: the task is tied to that conversation and turn (GET …/tasks/{tid}/work `chat`, task.work `chat` and `chat_entry`), `run.live` is true while the turn works, Start leaves it be, and the conversation's own person steers the turn from the task."
  - "Was true: a task read filled `run` only for running Afi tasks. Is true now: it is filled for running chat, named agent and crew tasks too."
---
Who reads a tied conversation follows the conversation's own sharing: its person reads every line, someone the chat is shared with reads person and agent lines only, and anyone else reads only `private: private_chat`. Only the conversation's person steers it.
