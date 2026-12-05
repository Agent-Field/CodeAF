---
kind: changed
title: a moved chat's tools are looked at together, and a probe that could not start is asked again alone
pr: 3043
surface: [engine, app]
invalidates:
  - "Was true: a chat arriving on a computer asked each tool's version one after another, and a tool the chat had used that the probe table also knows was asked twice, so the arrival lasted as long as every probe added together (5.8 s in the move test on a laptop with 15 tools). Is true now: the names are made distinct and asked at most eight at a time, so the arrival lasts about as long as its slowest tools, a few at a time, rather than all of them added together; a tool that never answers still ends at its own five-second deadline with no version and still counts as present, so an arrival with such a tool cannot finish sooner than that."
  - "Was true: a version probe that could not be started (no file descriptor, process or memory left, or a file that cannot be run) was the same as a tool that printed nothing: the tool counted as present with no version. Is true now: when probes run together, one that never got to start is asked once more by itself after the others have ended, with its own five-second deadline, so a busy computer cannot hide a tool's version, such as the PostgreSQL major version a kept service was made with; a probe that cannot start the second time either, and a tool that answered by failing, printing nothing or hanging until its deadline, are present with no version exactly as before and are never asked again."
---

The probe itself, its command, its deadline, its words and the value it builds are unchanged. The
two-second bound on reading a moved chat's process records is also unchanged: an arrival that runs
past it still reads "engine: context deadline exceeded".
