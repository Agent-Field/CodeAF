---
kind: fixed
title: An unassigned queued job on a team organization says it waits for someone to be put on it
pr: 3154
surface: [factory]
invalidates:
  - "An unassigned queued job on a team organization used to show the generic 'Waiting to start' / 'Queued. Waiting for an available runner.' presentation with Jobs at once advice, although no runner there ever takes a job with nobody on it; it now shows waiting_for_assignee ('Waiting for an assignee') saying that nobody is on the job and assigning it starts it."
---

On a team organization every job runs as the person it belongs to: the server runner takes only jobs that have a person, and member runners never take unassigned work. A queued job with no one on it (not held, not run on AgentField, not waiting for its computer) now presents `state_presentation.kind` `waiting_for_assignee`, titled "Waiting for an assignee", with "Nobody is on this job, and jobs here run as the person they belong to. Assign it to someone to start it." The words name no runner, so every reader who can see the job sees them.
