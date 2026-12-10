---
kind: fixed
title: PR following remembers unreadable GitHub checks and waits out rate limits
pr: 0 # Assign the real number when a pull request is opened.
surface: [factory, engine]
invalidates:
  - "Following PR used to request unreadable check results on every poll; permission denials now stand for one hour per repository, credential and API in the process."
  - "A denial from either check API discarded the other results; readable statuses or check runs now remain available for monitoring and repairs, while readiness still requires complete verification."
  - "Jobs with neither check API readable waited without an actionable explanation; they now use the existing needs-you outcome and log the missing permissions once per job."
---

Check polling shares rate-limit backoff per API host and credential until the
reset or Retry-After deadline, with a one-minute fallback when neither is given.
Rate-limit responses never become cached permission denials. Existing ETag
revalidation remains in use. A new credential probes permissions immediately;
a recovered observation releases only the permission-owned pause.
