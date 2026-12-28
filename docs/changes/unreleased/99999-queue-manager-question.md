---
kind: internal
title: The Factory stop test queues the person's question before the runner can finish
pr: 99999
surface: [factory]
invalidates: []
---

A blocked model handler does not keep the turn alive after Stop. The test now submits the question while the turn is still running, so it always exercises the queued reply.
