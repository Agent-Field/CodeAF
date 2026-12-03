---
kind: added
title: An operator can remove a repository from the factory
pr: 3027
surface: [factory, app, docs]
invalidates:
  - "Was true: a repository could only be turned off (its jobs hidden, its connection kept); nothing removed it from the factory. Is true now: `DELETE /v1/repos/{owner}/{repo}` (over the app protocol, `factory.repo_remove`, announced in `hello` as the feature of the same name) removes a connected repository for the operator: it leaves the watched list, the factory forgets its keeper and branch prefix, nothing works on it, and the removal is recorded as the operator's `disconnected repo`. Its finished jobs stay on the queue (Done) and readable. GitHub's link, tokens and discovered list are not touched. A repository with a job running, queued or waiting on a person is refused (409 `has_running`) and nothing changes; there is no stop-and-remove."
---

Connecting the repository again (Add repos) starts it fresh; its unstarted
Backlog jobs, hidden while it is removed, come back with it.
