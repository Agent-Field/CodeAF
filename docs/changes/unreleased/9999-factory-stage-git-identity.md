---
kind: fixed
title: Factory stages keep the job’s Git identity when a conversation opens
pr: 9999
surface: [factory, docs]
invalidates:
  - "Opening a stage could discard its Git identity and process markers. Commands now keep the job’s author and committer and the step and job markers when the stage opens or resumes."
---

A stage can commit even when the runner has no Git user configured.
