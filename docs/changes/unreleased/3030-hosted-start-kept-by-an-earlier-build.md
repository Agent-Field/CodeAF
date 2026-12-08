---
kind: fixed
title: A hosted start keeps its uncertainty across an app or server upgrade
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: after the app's record of hosted starts moved to the organization, its address and the signed-in handle, a start an earlier build had kept under the organization and the start's key alone was not read, so on a server without `org_hosted_create_key` a retry of a start whose create's answer was lost made a second chat and sent its first message again. Is true now: with no start of its own, `agents.create` reads that older record for seven days from its start. Its chat is never opened from it, since who made it is unknown: the try is held as `uncertain` with reason `create_unconfirmed` until the person starts a new chat (`resend`). One whose create's answer was lost is held the same way while the signed-in account's own list shows a chat made since it began, and is made once otherwise. Its key asking for another project, model or client id is refused as reused. Whether the server was sent its key is unknown, so this holds on a server that keeps create keys too."
  - "Was true: a start whose lost try went to a server without `org_hosted_create_key` was sent its key with no look at the list once that server listed the feature, and the server, which never saw the key, made a second chat. The same held for a lost `resend`, which goes under a key of its own. Is true now: the app's record of a lost try says whether the server was sent the start's own key (`keyed`; a record without it, from an earlier build, was not), and a try that was not is held while the signed-in account's own list shows a chat made since, wherever the server keeps keys now. A try that was sent its key is answered by the server, as before."
---

Only profiles that ran an earlier build of this change, or a server upgraded
between a lost try and its retry, see the hold.
