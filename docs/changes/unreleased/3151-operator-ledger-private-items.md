---
kind: fixed
title: Operator spend ledger blanks other members' private projects and private chats
pr: 3151
surface: [factory]
invalidates:
  - "GET /v1/org/spend/ledger used to short-circuit project and chat visibility checks for the operator, revealing another member's private project id and private chat ids inside shared projects. The operator now goes through the same visibility checks as a named administrator, blanking project and chat fields for items the operator cannot view while keeping row amounts and totals unchanged."
---

The organization spend ledger keeps every person's spending rows and totals intact for administrators while applying `canSee` and `chatsMaySee` for the operator too, so another member's private projects and private chats in shared projects are blanked instead of named.
