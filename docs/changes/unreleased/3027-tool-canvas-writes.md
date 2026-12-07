---
kind: added
title: A command that wrote a canvas names it on its work log row
pr: 3027
surface: [engine, app]
invalidates:
  - "Was true: a turn that changed a sheet, doc or board through the canvas tool reported no change at all, because only edit tools carried `files`, so the app read the turn as having changed nothing. Is true now: a run that ended well carries `canvases` ([{canvas, frame}]) on its turn.tool end row and on its tool entry, read from the canvas tool's own answer to each write (the stored seq and the canvas link); a read, a failed run and a printed link with no seq name nothing."
---
