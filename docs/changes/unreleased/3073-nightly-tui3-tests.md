---
kind: fixed
title: Terminal settings show the Afi mail triage switch under Privacy
pr: 3073
surface: [chat, docs]
invalidates:
  - "The afi.mail_triage switch could only be changed in the desktop app's Settings. Terminal chat now lists it on the Privacy tab of its settings panel and finds it in settings search."
---

Two terminal settings tests that failed intermittently on slow runners now wait
for the events they check, without retries or longer deadlines.
