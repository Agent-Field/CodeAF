---
kind: changed
title: a fired reminder is one thread in Afi's Today, and saved steps keep their words
pr: 3028
surface: [app, engine, docs]
invalidates:
  - "A reminder's or a watch's fired line waited only in the Inbox. It is now also one thread in Afi's Today (Needs you), updated in place by the next line, and dismissing it in either place clears both."
  - "A saved tool entry carried no label, so a reopened chat named its steps differently from the live one. Saved entries now carry the label the live row ended with."
  - "ws_remind said 'Setting up a reminder' for a watch too. A call with a look now says 'Setting up a watch'."
  - "A spend row settled from a receipt fetched later kept the asked alias as its model. It now names the model the receipt says served the call, with the alias in model_requested."
---

The Today thread is read off the order's own runs, as the Inbox item is; it
asks nothing and pings nobody.
