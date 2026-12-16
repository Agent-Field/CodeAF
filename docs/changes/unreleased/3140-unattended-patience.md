---
kind: changed
title: Runs nobody watches keep trying through provider errors for four and a half minutes, not 90 seconds
pr: 3140
surface: [engine, factory, docs]
invalidates:
  - "codeaf chat --once, factory step conversations, and codeaf exec and codeaf do without a terminal gave up on a failing call after 90 seconds like a watched chat turn; they now keep trying for the unattended figure, 4 minutes 30 seconds on hosted endpoints by default, and wait out a sole-road rate limit for up to 10 minutes."
  - "codeaf exec and codeaf do ignored response.attempts and CODEAF_RESPONSE_ATTEMPTS; every command now publishes them when it loads the profile."
---

The patience rides on the call, not the role, so routing, pinned models, phase notices and live-session watching are unchanged. Watched chats and `codeaf plan` keep the 90-second turn.
