---
kind: fixed
title: A hosted start kept by an earlier build keeps its uncertainty after the upgrade
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: after the app's record of hosted starts moved to the organization, its address and the signed-in handle, a start an earlier build had kept under the organization and the start's key alone was not read, so on a server without `org_hosted_create_key` a retry of a start whose create's answer was lost made a second chat and sent its first message again. Is true now: with no start of its own, `agents.create` reads that older record for seven days from its start, on a server that keeps no create keys only. Its chat is never opened from it, since who made it is unknown: the try is held as `uncertain` with reason `create_unconfirmed` until the person starts a new chat (`resend`). One whose create's answer was lost is held the same way while the signed-in account's own list shows a chat made since it began, and is made once otherwise. Its key asking for another project, model or client id is refused as reused. A server that keeps create keys is sent the key and answers for it, as before."
---

Only profiles that ran an earlier build of this change hold such a record.
