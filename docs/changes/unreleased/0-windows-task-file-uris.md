---
kind: fixed
title: Open Windows drive paths from task transcript file references
pr: 0
surface: [chat, engine]
invalidates:
  - "On Windows a task row's local file URI could fail in the read tool and in the task record reader. Both readers now accept absolute drive-letter paths carried by those references."
---

Task references can be read as printed on Windows, including filenames containing spaces and percent signs.
