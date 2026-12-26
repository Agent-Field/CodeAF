---
kind: fixed
title: Background reports stay visible after switching back to a chat
pr: 3174
surface: [chat]
---

When you return to a hosted chat, the next worker report now reaches the
active tab. Previously, a listener left behind by the earlier visit could
consume the report and discard it, leaving the chat looking out of date.
