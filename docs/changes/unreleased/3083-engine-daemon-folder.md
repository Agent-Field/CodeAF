---
kind: fixed
title: The engine daemon no longer locks the folder of the run that started it
pr: 3083
surface: [engine]
---

The background engine that later runs share used to keep the first run's
folder as its working folder. On Windows that folder could not be deleted
while the engine lived. The engine now works from its own folder under
codeaf's home.
