---
kind: fixed
title: A floating model id ("~vendor/model-latest") is priced by its alias target, so Afi's brain answers on it
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: with a floating id such as `~deepseek/deepseek-v4-flash-latest` as the model, priced role calls (Afi's brain, role drafts) looked up the router's endpoints for the floating id itself, found none, and refused with \"the configured model has no available price\"; a quoted provider call on one refused with \"no enforceable quote ceiling\". Is true now: the id's alias target's endpoints price both, the target read once an hour from the router's model list, and a reply the router serves as that target (by id or dated slug) counts as the quoted model for Afi's brain and knowledge recall."
---

The router lists endpoints only for concrete ids; a floating id's are its alias target's.
