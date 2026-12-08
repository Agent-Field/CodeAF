---
kind: added
title: One conditional access write, so an Undo of access never lands half way
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: putting access back (a People Undo) took several calls — grants added, the workstream's shares, grants removed — each checked only against what the item held at that call, so another admin's revocation between the Undo's read and its writes could leave older access restored before a later call failed. Is true now: an organization server that lists `org_access_batch` takes `POST /v1/resources/{kind}/{id}/grants/batch {expect?, add?, remove?, shares?}` and writes every grant add and removal, and on a workstream the legacy shares of the subjects named (`{kind, id, role}`, `role: \"\"` takes one out), in one transaction, only while each `expect` (`{subject, grants?, share?}`: those grants still stored and live, that exact share) still holds. Otherwise it answers 412 and writes nothing. The engine carries it as `factory.org_access_batch` and says `org_access_batch` in hello."
---

Each write in a batch is allowed exactly as its own route allows it, and the
answer names the grants it stored by id. An older server without the route is
unchanged; the desk does not write an Undo there that could stop half way.
