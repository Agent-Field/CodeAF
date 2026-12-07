---
kind: fixed
title: A share given again, or a task handed back, is a new unread notice
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: after a person read that something was shared with them or that a task was handed to them, sharing it again or handing them the same task again from the same person left only the old read notice. Is true now: each grant and each hand-off is its own notice; reading the history again or editing the task adds none."
  - "Was true: any new grant told its recipients that the item was shared with them. Is true now: a grant that gives someone nothing they did not already hold (lowering a role, turning a share into a grant) tells nobody."
---

Tasks carry `handed_at` beside `handed_by`: when that hand-off happened.
Notices already kept stay as they are, read or not.
