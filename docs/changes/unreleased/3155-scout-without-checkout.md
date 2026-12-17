---
kind: fixed
title: Look closer and repo reads work on organization servers without local checkouts
pr: 3155
surface: [factory]
invalidates:
  - "Was true: POST /v1/jobs/{id}/scout and GET /v1/repos/{owner}/{repo}/read returned 409 not_cloned whenever the factory server kept no local git checkout (including every organization server pod deployed on Kubernetes). Is true: when no checkout exists on a team server, both routes perform bounded read-only reads straight from GitHub using only the caller's own GitHub access, and refuse callers without GitHub access with github_access."
---

On a team or organization server that keeps no local git checkouts, Look closer
(`POST /v1/jobs/{id}/scout`) and `GET /v1/repos/{owner}/{repo}/read` now fall
back to bounded, read-only reads against GitHub's REST API using the caller's
own GitHub access (`factorygithub.Member`). Servers with a local checkout keep
reading the checkout unchanged.

The remote reader enforces the same deny list, binary sniff, entry/hit/line/byte
and time limits as local `reporead`, never follows redirects, and never falls
back to an organization repository-read grant or server token. A member with no
GitHub access on the server receives the existing `github_access` refusal in
words rather than `not_cloned`.
