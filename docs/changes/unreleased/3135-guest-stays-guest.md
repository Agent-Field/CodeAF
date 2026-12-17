---
kind: fixed
title: A project guest stays a guest when their link closes, and cannot import or request into projects
pr: 3135
surface: [factory, chat]
invalidates:
  - "Closing a guest invite link after the guest joined turned them into a full organization member. Closing a link now only stops new joins; removing the person in People ends a guest's standing."
  - "A project guest could import a workstream, list request destinations and send a request into a workstream. Those routes now answer 403 to a guest."
---
