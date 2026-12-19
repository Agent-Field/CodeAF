---
kind: fixed
title: An organization's server reads check runs as the job's person when its token cannot
pr: 3168
surface: [factory]
invalidates:
  - "The advice to give the server's GitHub token the Checks: read permission could not be followed by a fine-grained token, which GitHub offers no such permission, and every merge on such a server was refused. It is now read again with the GitHub sign-in of the job's person."
---

When the organization's read credential is refused check runs, the Factory reads them once more with the GitHub access of the job's person (the assignee, else the one who took or started it), for that one read of that job's pull request. A job with no person, or a person with no GitHub access, keeps the refusal, and its text now names the person's GitHub sign-in, a GitHub App with Checks: read, or a classic token with the repo scope.
