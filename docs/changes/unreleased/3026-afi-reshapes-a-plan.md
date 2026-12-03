---
kind: changed
pr: 3026
title: Afi on a Personal workstream can change who does a task not yet started and reorder a plan
surface: [chat, app, docs]
invalidates:
  - "ws_task_update told Afi that who does a person's task was the person's own press. On a Personal workstream it now takes done_by for a task that has not started, and after to move a task within its group; nothing starts, and starting work is still the person's press."
---
The workstream rules also say that milestones the person names are the plan's tasks, in their order. The organization
server's door refuses done_by and after in plain words; there they are changed in Tasks. A task's doer may also be a saved role
(agent:role:<id>) or the Factory in a repo (agent:factory:<owner/name>), kept on the task until Start; ws_tasks names
everyone who can do a task.
