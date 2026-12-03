---
kind: added
title: plugins.google_day reads your own Google for Today without a model
pr: 3027
surface: [engine]
invalidates:
  - "Was true: Personal Today had no model-free read of the person's own Google, so its aside showed no mail counts and no calendar (the org Factory's afi.sources served only organizations). Is true now: `plugins.google_day {timezone}` (hello `plugins.google_day`) answers the Inbox's `mail_counts {total, unread}` and today's `calendar_events` in the org source rows' shape, from the connected Google account only, skipping mail or calendar while its read capability is off; a Google that is not connected answers empty."
---
