---
kind: changed
title: The organization's server runner works each job's git and GitHub through that job's doors
pr: 3031
surface: [factory]
invalidates:
  - "Was true: the server's job git door existed but nothing called it, and the server runner's own clones, fetches, pushes and pull request calls had no GitHub access of their own. Is true now: each of them goes through the job's git door or its new GitHub API door, as the member who started the job, and every call is recorded at /v1/factory/git-audit."
---
A reasoner node that declares a `git_access` input is handed the job's doors and a job git access (`cfg_…`) in place of a
shared token; the pinned SWE-AF and PR-AF do not declare it yet (docs/design/factory-git-access-contract.md).
