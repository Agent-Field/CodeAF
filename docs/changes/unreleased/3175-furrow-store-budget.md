---
kind: fixed
title: The snapshot store stays within its 20 GB budget instead of filling the disk
pr: 3175
surface: [engine]
invalidates:
  - "The embedded furrow was v0.3.7. It is now v0.3.8."
  - "A save that missed its deadline wrote every file into the store again on each retry. A retry now reuses what the failed save already wrote."
  - "furrow's store budget never took effect after a save. It now runs after every save, failed ones included, and compacts a store that is over budget when that frees at least a tenth of it."
---

A large project whose saves kept missing the deadline left a 111 GB store on one
Windows machine. A store that is already over budget is compacted after its next
save, and saves in it wait while that runs. Snapshots that retention keeps can
still hold a store over its budget.
