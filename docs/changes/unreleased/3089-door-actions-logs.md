---
kind: fixed
title: A job's GitHub API door hands back an Actions job's log
pr: 3089
surface: [factory]
---

GitHub serves a failed Actions job's log only as a redirect to signed storage, and a job's
GitHub API door refused every redirect, so work through the doors (an organization's SWE-AF
CI fixer) never saw the log. For that one read the door now fetches the log itself, over
HTTPS from GitHub's Actions log storage only, without sending a credential, and hands back
its last 8 MiB. Every other redirect is still refused.
