---
kind: fixed
title: A runner removes old job folders when its disk runs low, not only after 14 days
pr: 9999
surface: [engine]
invalidates:
  - "A fenced job's state folder under the codeaf home's jail folder was removed only when its tmp had not been touched for 14 days; it is now also removed, least recently used first, when the disk is under a fifth free (at most 20 GB), until 30% (at most 30 GB) is free, and a folder used within the last six hours is never removed."
---

Each fenced job keeps a state folder under the jail folder of the codeaf home, holding its temp folder and a Go build cache. One CodeAF job left 5.5 GB there on the organization's hosted runner, so about nine such jobs inside 14 days would fill its 49 GB disk and every later job would fail. The age rule is unchanged. A second rule now reads the disk after it and, when under a fifth is free (or under 20 GB on a large disk), removes job folders least recently used first until 30% (at most 30 GB) is free. A folder used within the last six hours is never removed, because a running job touches its tmp on every command. When the disk cannot be read, only the age rule applies.
