---
kind: changed
title: Factory monthly caps pause the job and ask, job grants survive a restart, and nodes can carry their job's access
surface: [factory, docs]
invalidates:
  - "A Factory step that a repo, team or organization monthly cap stopped used to end with the cap's sentence. The job now pauses and asks the person who started it to carry on once the cap is raised, or stop."
  - "The organization server used to forget every Factory job's model access when it restarted, so a step running then lost its access. Grants are now kept in the Factory store with their expiry and ended when the runner ends them."
---
A job paused at a monthly cap waits under the spending limit with the cap's own sentence. Yes runs the step (or the
run_on job's run) again against the cap as it then stands; no stops the job. Auto never answers it, and only the person
who started the job can.

The runner now hands a step's node its job's own access in a `model_access` input field when the reasoner declares one.
A node that calls the door with it books every call to that job, even while other jobs run on the same node.

Limits: the pinned SWE-AF and PR-AF builds do not declare `model_access` yet, so their calls still use their service
access, and a call made while two jobs run on the same node is still recorded under no job.
