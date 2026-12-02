---
kind: fixed
title: A second start of one request is told busy, and the nightly's racing tests stop racing
pr: 3023
surface: [app, chat]
invalidates:
  - "Was true: a second caller of crews.create with start_manager and the same request_id could be answered uncertain while the first was still starting, because the start was marked live only after its claim was written. Is true now: the mark goes up before the claim can be read, so that caller is told busy and uncertain is kept for a claim another process holds or a start that stopped early."
  - "Was true: the nightly Full check on dev was red because of a handful of known-flaky tests and nobody knew why. Is true now: each cause is named in the pull request, and only the hosted-disclosure startup wait is still unexplained (its failure message now says what the startup was doing)."
---

The rest of the change is tests: the Spending tab test no longer inherits the
process-wide count of unpriced calls that another test left behind, and the
storage-off, provider, pass-through, background-after and hosted-disclosure
tests no longer depend on a background goroutine, a store write or a stopwatch
finishing in time.
