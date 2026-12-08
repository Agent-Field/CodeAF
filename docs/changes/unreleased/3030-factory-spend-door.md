---
kind: added
title: The app reads the Factory ledger, and a monthly cap asks a real question
pr: 3030
surface: [engine]
invalidates: []
---

The app serves the organization's Factory ledger (hello `org_factory_spend`):
spend by job, repo, person or team, one job's calls, and the top five of each,
read with the person's own access so admins see every job and others their own.
A job paused at a repo, team or organization monthly cap now carries that ask
as its `needs_you` question, kind `spend_cap`, with its own id. A yes runs the
step again only once the caps leave room for the quote the door refused; while
a cap is still in the way the job stays paused and says which.
