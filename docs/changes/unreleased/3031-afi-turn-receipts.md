---
kind: added
title: Afi's creations from the desk can be undone like the server agent's
pr: 3031
surface: [app, docs]
invalidates:
  - Only the organization's own agent kept turn receipts, so a task, file or automation the desk's Afi made through the person's token had no afi.turn.undo and no afi.turn.effects.
---

A task, file or automation create that says Afi wrote it (`words_by: "afi"`,
or a file's `made_by.kind: "afi"`) may name the desk's Afi `chat` and `turn`.
The server then keeps that turn's receipt, and `afi.turn.effects` and
`afi.turn.undo` with the same `{ws, chat, turn}` take the creation back under
the same rules as the server agent's: only the turn's own creations, within
the 30-second window, at the creation revision. Hello feature
`afi_turn_receipts` (engine hello and the server's `/v1/features`).
