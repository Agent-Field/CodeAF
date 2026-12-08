---
kind: fixed
title: A reply the router serves as a floating model id's alias target counts as the quoted model
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: with a floating id such as `~deepseek/deepseek-v4-flash-latest` as the model, a priced Afi brain or Library recall call that the router answered as the alias target (by id or dated slug) was refused with \"the reply did not come from the quoted model\". Is true now: that reply counts as the quoted model, since the call was priced by the same target."
---

Pricing a floating id by its alias target is CodeAF PR 3046; this covers the reply check after it.
