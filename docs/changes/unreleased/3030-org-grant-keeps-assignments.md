---
kind: fixed
title: Turning a project share into a grant keeps the person's open tasks with them
pr: 3030
surface: [engine]
invalidates:
  - "Was true: taking a person's share off a project handed their open tasks on even when a grant to them, their team or the organization still gave them edit. Is true now: their tasks move only in the projects they can no longer edit."
---

The Share sheet adds the grant before it takes the old share away, so giving an
Edit share an end date no longer reassigns that person's work, in the project
or in a project inside it.
