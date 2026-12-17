---
kind: fixed
title: Removed people's document streams end at once; private workstreams stay private in events and asks
pr: 3136
surface: [factory, chat]
invalidates:
  - "An open live-document stream kept delivering updates for up to 5 seconds after its person was removed or their share revoked. Removal now ends the stream at once, and every update is checked first."
  - "GET /v1/job-events returned outcomes of jobs in private workstreams the caller cannot see. It now hides them like the job list does."
  - "An access ask was kept only for a real private item, so the asker's own list told a private workstream from a missing id, and an ask on another person's My space was kept. Asks are now kept alike and only a real shareable item reaches anyone."
  - "PUT /v1/policy answered 403 for a private workstream and 200 for a missing one. Any workstream the caller cannot see now answers 404."
---
