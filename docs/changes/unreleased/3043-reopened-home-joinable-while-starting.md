---
kind: fixed
title: A computer that was only just opened takes a pairing code instead of refusing it as local work
pr: 3043
surface: [engine, app]
invalidates:
  - "A pairing code entered in the first moments after a computer was opened or reopened was refused with the words 'This computer has local work of its own', because the start's own temporary files, database journals and locked databases were read as work, and the approving computer was never asked. Those are now start-up contents: pairing waits for them, for about ten seconds at most, and goes on (a cancel ends the wait at once), and only something still locked after that, or work that is really there, is refused with the same words."
---

Joinable judged the home as it stood in one instant. A start writes files through a temporary name and creates its databases under a lock, so a code that arrived inside that window met an unknown name or a locked database and was counted as the person's own work.
