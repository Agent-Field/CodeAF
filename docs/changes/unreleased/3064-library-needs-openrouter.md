---
kind: fixed
title: The Library says it needs OpenRouter instead of failing unseen
pr: 3064
surface: [engine, app]
invalidates:
  - "Was true: on a home with no OpenRouter connection (a local model only), every Library build failed before calling a model with \"knowledge compilation requires an OpenRouter API key\", the reason stayed in the vault, and knowledge.build answered {} and failed again 8 ms later. Is true now: the pass stops with knowledge.NeedsOpenRouterNotice (ErrNeedsOpenRouter from the compiler), knowledge.snapshot's build carries error, and knowledge.build and a capped build answer model_unavailable with that notice while OpenRouter is not the connected default source (knowledgeKey, shared with the background worker)."
---
