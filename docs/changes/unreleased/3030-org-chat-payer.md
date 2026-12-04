---
kind: added
title: factory.org_chat_payer says who pays for a project chat or a coding chat before anyone types
pr: 3030
surface: [engine]
invalidates:
  - "Was true: a member learned whose key and whose limit a chat spent only when the chat refused a message. Is true now: `factory.org_chat_payer {project?, coding?, chat?}` (hello `org_chat_payer`, `GET /v1/me/chat-payer`) answers the chat's kind, its model when the server knows it, the key (`org` or `own`), the monthly limit it counts against when the caller may read it, the sentence that stops it now, and who can raise that limit: the operator for a person's own monthly limit, and for a project's limit its owner and the operator when the policy lets the operator edit the project."
---

A project chat always runs on the organization's key and counts against the
caller's own monthly limit in their space, or the project's limit when the
project has one. A coding chat uses the caller's own OpenRouter key when they
stored one (an own key that cannot be opened is still named `own`, with the
sentence that pauses the chat) and counts against the caller's own monthly
limit. A coding chat's model is chosen where it runs, so the answer leaves it
out. The organization's cap is never shown as an amount. Bots are refused, and
a guest may ask only about a project they were invited to; an existing coding
chat is answered to its owner only.
