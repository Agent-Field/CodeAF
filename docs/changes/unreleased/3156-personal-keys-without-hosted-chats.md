---
kind: fixed
title: Members can store personal GitHub keys on a team organization server without hosted chats
pr: 3156
surface: [factory]
invalidates:
  - "Was true: a team organization server opened the sealed personal key store and mounted /v1/hosted/keys only when hosted chats (CODEAF_HOSTED_URL) were configured, so personalKeysServed was false and password or passkey members could not add GitHub access in Settings for Factory jobs. Is true: a standalone team organization server with a store reads and validates CODEAF_SERVER_KEY, opens the sealed personal key store once, mounts /v1/hosted/keys, and serves personalKeysServed, memberGitHub, runnerGitHubAccess and member-removal cleanup whether or not hosted chats are configured."
---

A standalone team organization server (`codeaf factory serve` in team mode,
excluding solo and in-app servers) now opens the sealed personal key store from
`CODEAF_SERVER_KEY` and mounts `GET /v1/hosted/keys` and
`PUT|DELETE /v1/hosted/keys/{provider}` even when hosted chats
(`CODEAF_HOSTED_URL`) are off. `GET /v1/org/scope` reports
`personal_keys.served` from that store, and Factory jobs read a member's stored
GitHub access through `memberGitHub` and `runnerGitHubAccess`. Stored personal
model keys do not change org-server AI calls or project chat payers when hosted
chats are off, and guests remain refused on the key routes.
