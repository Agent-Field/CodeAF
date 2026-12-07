---
kind: fixed
title: A notice whose source its reader lost no longer names that source in its id
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: a blanked activity notice (\"Source unavailable\") kept an id such as `canvas/<canvas>/<comment>` or `share/chat/<chat>`, and a cursor built from it carried the same. Is true now: it is sent under a random id of its own, which `before_id` and `read` accept; a notice its reader may open keeps the id it always had."
---

The wire shape of `factory.org_activity` and `factory.org_activity_update` is
unchanged. Every kept notice and read mark survives; each is given its own id
when the server opens its database.
