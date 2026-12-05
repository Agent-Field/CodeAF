---
kind: changed
title: a moved chat's tools are looked at together, and an unchanged services.json is not rewritten
pr: 3042
surface: [engine, app]
invalidates:
  - "Was true: a chat arriving on a computer asked each tool's version one after another, and a tool the chat had used that the probe table also knows was asked twice, so the arrival lasted as long as every probe added together (5.8 s in the move test on a laptop with 15 tools). Is true now: the names are made distinct and asked at most eight at a time, so the arrival lasts about as long as its slowest tools, a few at a time, rather than all of them added together; a tool that never answers still ends at its own five-second deadline with no version and still counts as present, so an arrival with such a tool cannot finish sooner than that."
  - "Was true: a start of codeaf app always wrote services.json back before its hello (a temporary file, a sync, a rename and a sync of the folder), even when the bytes were the ones it had just read. Is true now: the first save of a start writes only when the file is not already exactly what would be written (a regular file with one name, mode 0600, the same bytes), and syncs the file and its folder instead; a fresh home, another layout, another boot, a looser mode, a link, a second name or a changed record are written as before with the same bytes, and on Windows the file is always written. A start whose only change would have been rewriting identical bytes now succeeds in a folder that cannot take a new file, where it used to leave the services off."
---

The probe itself, its deadline, its words and the value it builds are unchanged; so is every byte
services.json holds. The two-second bound on reading a moved chat's process records is also unchanged:
an arrival that runs past it still reads "engine: context deadline exceeded".
