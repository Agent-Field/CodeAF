---
kind: added
title: Tool steps carry a plain-words label in the tense of where they are
pr: 3028
surface: [app, docs]
invalidates:
  - A turn.tool row named its step only by tool id and title, so each client wrote its own words for tools; turn.tool now carries label, written by the engine.
---

`label` on `turn.tool` reads "Checking Gmail" while the call runs, "Checked
Gmail" once it ended well and "Couldn't check Gmail" once it did not. Every
tool a chat or Afi can call has its own words in one table, held whole by a
law test; a connector's own tool is said by the connector's display name, and
any other tool by generic words, never its id. Saved history rows do not carry
it yet.
