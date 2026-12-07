---
kind: fixed
title: The organization's server runner can mark a pull request ready and read resolved review threads
pr: 3031
surface: [engine]
invalidates:
  - "Was true: a job's GitHub API door on the organization server refused every GraphQL call, so a job on the server runner could not mark its draft pull request ready, resolve a review thread or read which review threads were resolved. Is true now: `POST /v1/factory/github/{job}/graphql` forwards exactly the four GraphQL operations a job sends (mark ready, resolve a review thread, read a pull request's review threads, page a thread's comments), with exactly their variables, for the job's own repository only; anything else is refused before it reaches GitHub, and each call is recorded as `graphql/{operation}`."
  - "Was true: a clone or fetch through a job's git door had no time limit. Is true now: the runner's clone through the door and the server's fetch through it are given up after 15 minutes, as a direct clone is."
---
A job on the organization's server runner can now finish publishing its pull request: the GitHub API door opens the
GraphQL operations the job sends, each held to the job's own repository. A clone or fetch through the job's git door
stops after 15 minutes, like a direct clone.
