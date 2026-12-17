---
kind: changed
title: Factory uses Normal priority by default and requires a person to confirm a reviewed merge
pr: 3163
surface: [factory, app, chat]
invalidates:
  - "Unmarked jobs used to run after Low. They now share the Normal queue position without acquiring an explicit priority mark."
  - "A manager conversation could request a merge. A person now reviews the current change and confirms the merge on the job page, including in Auto."
---

Factory keeps work on its existing branch during recovery and checks proof against measured results. A personal runner can take its owner's jobs when the organization allows fallback and no eligible organization runner is online. An organization can restrict execution to its own runners.
