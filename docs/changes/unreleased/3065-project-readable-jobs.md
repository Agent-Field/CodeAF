---
kind: fixed
title: Project job summaries and updates only include jobs the viewer can read
pr: 3065
surface: [factory]
invalidates:
  - "Viewing a project previously included every job in its counts, job list, go-ahead and limits spending, dependency references, decisions, threads and activity. These now include only jobs whose repositories the viewer can read; a dependency on another job still reads as waiting, without naming it."
---

Project job activity and live updates also require access to the job's
repository. Existing activity records follow the same checks. Members who can
read every job and solo servers retain their existing project views.
