---
kind: fixed
title: A grant removal answers done only when it deleted the grant itself
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: two removals of one grant that both read it before either wrote both answered success (204), so each announced, recorded and handed on the removal, and a client credited itself with a removal another editor made. Is true now: `DELETE /v1/resources/{kind}/{id}/grants/{grant}` answers success only when its own transaction deleted the row; the other answers 404 and records, announces and hands on nothing."
---

The desk reads that 404 as the grant being gone already: its cleanup is done,
and the removal is not counted in the Undo of its edit.
