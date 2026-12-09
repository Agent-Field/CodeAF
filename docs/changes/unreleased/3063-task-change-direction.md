---
kind: added
title: Words on an agent's cut-off task start its work again with them as the new direction
pr: 3063
surface: [engine, factory, app]
invalidates:
  - "Was true: with no run going, words typed on a task (POST .../work/messages) were refused as conflict with reason idle unless the task was a done Afi task. Is true now: on an agent's task that was stopped, interrupted, failed or did not report back, the owner's or last starter's words start its doer again, told to go on from where it stopped and follow them, and can_direct on the conversation says when they would."
---

It is a Start: the task says running only once the doer took it, and a start
the doer cannot take leaves the task as it was, adds a note saying why after the
words, and answers as a Start's refusal does. A bot's words on such a task are
forbidden, as a bot's Start is. `can_direct` is relayed to the desk on
`factory.org_workstream_task_work`. Every other case is unchanged: a steer while
a run goes, a revision on a done Afi task, and the idle refusal on anything
else, such as a task that is up next or one a person does.
