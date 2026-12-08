---
kind: added
title: An automation can be deleted for good
pr: 3030
surface: [engine, app]
---

`orders.delete {id}` (hello `orders.delete`) takes an automation away in any
state, with its runs and their history, and says `order.removed`. A proposal
card still up is answered with No. `orders.archive` still keeps one.
