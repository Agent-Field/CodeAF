---
kind: added
title: Task models can go back to the workspace default
pr: 3027
surface: [engine, app]
invalidates:
  - "Was true: once One model for every task (or Auto) was chosen, nothing returned Task models to the workspace default; only Auto per role or another model could be picked. Is true now: settings.models.set takes mode `default` (hello `settings.models.default`), which drops the chosen one model and writes `models.tasks.mode=default`, so every role follows the workspace default model, even on a profile that set Auto up, and a later rule or pin change does not freeze it. settings.models.get says `follows_default` whenever one_model is the followed workspace default (a fresh workspace included)."
---
