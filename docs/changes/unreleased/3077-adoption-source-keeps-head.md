---
kind: fixed
title: A moved chat that saved a turn on its new computer continues there after a reopen
pr: 3077
surface: [app, remote]
invalidates:
  - "Recording which computer a moved chat came from recomputed the adoption's file boundaries, so after the new computer had saved a newer turn the old adopted head could count as current again and a reopen refused to continue the chat. The boundaries now stay as they were at adoption, and the newer local save stays the head."
---
