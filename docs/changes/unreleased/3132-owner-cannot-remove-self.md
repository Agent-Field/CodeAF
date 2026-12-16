---
kind: fixed
title: The owner can no longer remove their own account from the organization's People table
pr: 3132
surface: [chat, factory]
invalidates:
  - "DELETE /v1/people/{owner}/sessions answered 200 for the organization's owner and removed their account, so the organization stayed claimed in their name with nobody able to reach an owner-only route. It now answers 422 with \"the organization's owner cannot be removed\" and touches nothing."
---

The organization is claimed in its owner's name, so removing the owner locked
every owner-only route behind an account that no longer existed. The route now
refuses the owner's own handle before anything is revoked, the way
`PUT /v1/people/{owner}/role` already refused to change the owner's role.
