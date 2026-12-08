---
kind: fixed
title: A project grant that is removed or expires hands on the open tasks of whoever lost edit
pr: 3030
surface: [engine]
invalidates:
  - "Was true: once a project share had become a grant, removing that grant or letting it expire left the person's open tasks with them, though they could no longer open the project. Is true now: their open tasks in that project and in projects inside it go to someone who can still edit each one, handed on by the system when the grant expired; anyone who still has edit another way keeps theirs."
  - "Was true: the recipient was chosen once from the outer project, so a fallback who lost the same grant left the task where it was, and a project inside it got the outer project's fallback. Is true now: each project picks the person who removed the grant, else its own fallback, else its steward, else its owner, the first of them who can still edit it; when none can, the task goes to Everyone (\"Handed to everyone\")."
---

Each project is asked on its own, as when a share is taken away: a person who
still edits through a share, another grant to them, their team or the whole
organization, or a grant on the project around it keeps their tasks there.
Work is never handed to someone who cannot open the project.
