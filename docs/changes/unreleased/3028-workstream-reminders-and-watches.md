---
kind: added
title: a workstream sets up reminders and watches, and a fired line waits in Needs you
pr: 3028
surface: [app, engine, chat, docs]
invalidates:
  - "orders.create made only work orders, so a reminder or a watch asked for in a workstream could only become a recurring draft. It now takes kind reminder or watch, with a watch's condition and look, announced by the hello word workstream_reminders."
  - "A workstream's conversation was told it could not set up anything on a clock. A Personal workstream's conversation now has ws_remind, which proposes a reminder or a watch on a card; only work on a clock is still set up under People and rules."
  - "An order that answers nowhere said a fired reminder only on its own row. A reminder's or a watch's said line now also opens an Inbox item that waits until it is dismissed."
---

Both are saved proposed like every workstream order, so nothing runs before
the person agrees to it, and neither asks before a run because neither does
work. An organization's workstream gets neither: its orders run on its server.
