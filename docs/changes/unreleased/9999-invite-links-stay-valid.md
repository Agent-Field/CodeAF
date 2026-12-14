---
kind: fixed
title: Creating another invitation keeps earlier invite links working
pr: 9999
surface: [factory, docs]
invalidates:
  - "Inviting the same name twice without an email used to replace the first link. Each invitation now has its own one-use link, even when older clients call everyone Someone."
  - "Inviting the same email again used to replace the link. It now updates the pending invitation and extends the same link for seven days when the server can recover it."
---

Use **Replace invite link** to invalidate a link you already shared.
Older invitations stored only as a hash still need a new link when sent again.
