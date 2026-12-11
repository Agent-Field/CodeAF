---
kind: fixed
title: A task on a single provider waits out a rate limit instead of failing
pr: 3092
surface: [engine]
---

When several runs share one subscription connection, such as a Z.ai coding
plan, the provider answers some requests with "Rate limit reached for
requests". A task's call already waited and retried, but gave up after four and
a half minutes and ended the run, even with most of the plan's quota unspent.
A task call with no other machine or model to move to now keeps waiting for up
to ten minutes from its first rate-limited answer. Calls that can move
elsewhere, and turns you are watching, keep their shorter bound.
